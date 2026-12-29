package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Moderation journal actions (DESIGN "Transparency without personal data").
const (
	JournalListingHidden    = "listing_hidden"
	JournalMemberSuspended  = "member_suspended"
	JournalMemberReinstated = "member_reinstated"
	JournalMemberWarned     = "member_warned"
	JournalMemberBanned     = "member_banned" // on the whole server, by its admin
	JournalMemberUnbanned   = "member_unbanned"
	JournalReportDismissed  = "report_dismissed"
)

// JournalTarget describes whom an action was about by numbers only: never a
// name, a listing title or a photo.
type JournalTarget struct {
	Kind     string    `json:"kind"` // listing or member
	Deals    int64     `json:"deals"`
	Positive int64     `json:"positive"`
	Negative int64     `json:"negative"`
	Since    time.Time `json:"since"`    // on the service since
	Invitees int       `json:"invitees"` // suspended with the member
}

// JournalEntry is one record of the hash chain.
type JournalEntry struct {
	ID          int64
	CommunityID int64
	Action      string
	Reason      string
	Target      JournalTarget `gorm:"serializer:json"`
	CreatedAt   time.Time
	PrevHash    []byte
	Hash        []byte
}

func (JournalEntry) TableName() string { return "mod_journal" }

// canonical is what the hash covers. JSON of a fixed struct is stable: field
// order is the declaration order and times are UTC with microseconds, the
// precision timestamptz keeps. journalID is the community's id on the server
// where the journal began.
func (e JournalEntry) canonical(journalID int64) []byte {
	t := e.Target
	t.Since = t.Since.UTC().Truncate(time.Microsecond)
	b, _ := json.Marshal(struct { //nolint:errchkjson // plain values only
		CommunityID int64         `json:"community_id"`
		Action      string        `json:"action"`
		Reason      string        `json:"reason"`
		Target      JournalTarget `json:"target"`
		CreatedAt   string        `json:"created_at"`
	}{journalID, e.Action, e.Reason, t, e.CreatedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)})
	return b
}

func (e JournalEntry) computeHash(journalID int64) []byte {
	h := sha256.New()
	h.Write(e.PrevHash)
	h.Write(e.canonical(journalID))
	return h.Sum(nil)
}

var genesis = make([]byte, sha256.Size)

func (db *DB) journalID(ctx context.Context, communityID int64) (int64, error) {
	var id int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT coalesce(journal_id, id) FROM communities WHERE id = ?`, communityID).Scan(&id).Error
	return id, translate(err, "journal id")
}

// AppendJournal adds an entry to the community's chain; call it in the
// transaction of the action it records.
func (db *DB) AppendJournal(ctx context.Context, communityID int64, action, reason string, target JournalTarget, now time.Time) error {
	g := db.Gorm.WithContext(ctx)
	// Serialises appends per community so two entries never share a parent.
	if err := g.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('mod_journal', ?))`, communityID).Error; err != nil {
		return translate(err, "lock journal")
	}
	journalID, err := db.journalID(ctx, communityID)
	if err != nil {
		return err
	}
	var last []JournalEntry
	if err := g.Where("community_id = ?", communityID).Order("id DESC").Limit(1).Find(&last).Error; err != nil {
		return translate(err, "last journal entry")
	}
	prev := genesis
	if len(last) > 0 {
		prev = last[0].Hash
	}
	target.Since = target.Since.UTC().Truncate(time.Microsecond)
	e := JournalEntry{CommunityID: communityID, Action: action, Reason: reason, Target: target,
		CreatedAt: now.UTC().Truncate(time.Microsecond), PrevHash: prev}
	e.Hash = e.computeHash(journalID)
	return translate(g.Create(&e).Error, "append journal")
}

// Journal returns a community's latest entries, newest first.
func (db *DB) Journal(ctx context.Context, communityID int64, limit int) ([]JournalEntry, error) {
	var out []JournalEntry
	err := db.Gorm.WithContext(ctx).Where("community_id = ?", communityID).Order("id DESC").Limit(limit).Find(&out).Error
	return out, translate(err, "list journal")
}

// VerifyJournal walks a community's whole chain; it returns the id of the
// first entry that does not verify, or 0 if the chain is intact.
func (db *DB) VerifyJournal(ctx context.Context, communityID int64) (int64, error) {
	journalID, err := db.journalID(ctx, communityID)
	if err != nil {
		return 0, err
	}
	var broken int64
	prev := genesis
	var batch []JournalEntry
	err = db.Gorm.WithContext(ctx).Where("community_id = ?", communityID).Order("id").
		FindInBatches(&batch, 500, func(_ *gorm.DB, _ int) error {
			for _, e := range batch {
				if broken != 0 {
					return nil
				}
				if !bytes.Equal(e.PrevHash, prev) || !bytes.Equal(e.Hash, e.computeHash(journalID)) {
					broken = e.ID
					return nil
				}
				prev = e.Hash
			}
			return nil
		}).Error
	if err != nil {
		return 0, translate(err, "verify journal")
	}
	return broken, nil
}

// JournalCommunities lists communities that have journal entries.
func (db *DB) JournalCommunities(ctx context.Context) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT DISTINCT community_id FROM mod_journal ORDER BY 1`).Scan(&ids).Error
	return ids, translate(err, "list journal communities")
}

// TrustNumbers are the journal's picture of a user at the moment of an action.
func (db *DB) TrustNumbers(ctx context.Context, userID int64) (JournalTarget, error) {
	var t JournalTarget
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT u.created_at AS since,
			(SELECT count(*) FROM deals d JOIN listings l ON l.id = d.listing_id
				WHERE d.status = 'completed' AND NOT d.auto_completed AND (d.buyer_id = u.id OR l.seller_id = u.id)) AS deals,
			(SELECT count(*) FROM reviews r WHERE r.target_id = u.id AND r.positive) AS positive,
			(SELECT count(*) FROM reviews r WHERE r.target_id = u.id AND NOT r.positive) AS negative
		FROM users u WHERE u.id = ?`, userID).Scan(&t).Error
	if err != nil {
		return JournalTarget{}, translate(err, "trust numbers")
	}
	if t.Since.IsZero() {
		return JournalTarget{}, fmt.Errorf("trust numbers: %w", ErrNotFound)
	}
	return t, nil
}
