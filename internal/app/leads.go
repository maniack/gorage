package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/store"
	tgauth "github.com/maniack/gorage/internal/telegram/auth"
)

const (
	// proofTTL is how old a launch may be when it is used here.
	proofTTL = 10 * time.Minute
	// minOutage: a main server gives way by itself only to a switch made
	// during an outage this long. A restart is no reason to lose the lead.
	minOutage = time.Hour
)

// Lead proves that somebody made a server the main one of a community. It
// carries everything another server needs to check it (FEDERATION §5).
type Lead struct {
	Community string                `json:"community"`
	Term      int64                 `json:"term"`
	Server    federation.SignedCard `json:"server"`
	BotID     int64                 `json:"bot_id"`
	InitData  string                `json:"init_data"` // without the hash
}

// startParam ties a launch to one action on one server. Telegram allows 64
// characters.
func startParam(action, community string, server []byte, term int64) string {
	h := sha256.Sum256(fmt.Appendf(nil, "gorage-%s-v1\n%s\n%x\n%d", action, community, server, term))
	return action + "_" + base64.RawURLEncoding.EncodeToString(h[:])
}

// withoutHash drops the part with which one could sign in to the bot's
// server; the signature does not cover it.
func withoutHash(initData string) string {
	q, err := url.ParseQuery(initData)
	if err != nil {
		return ""
	}
	q.Del("hash")
	return q.Encode()
}

// ownProof checks a launch of this server's own Mini App by the caller.
func (s *Backups) ownProof(p Principal, initData, param string) error {
	if s.cfg.BotID == 0 {
		return ErrDisabled
	}
	proof, err := tgauth.VerifyProof(initData, s.cfg.BotID, s.proofKey)
	if err != nil || proof.UserID != p.User.TgID || proof.StartParam != param {
		return invalid("init_data", "open the app again from the button")
	}
	if age := s.now().Sub(proof.At); age > proofTTL || age < -time.Minute {
		return invalid("init_data", "too much time has passed; press the button again")
	}
	return nil
}

// --- The backup side

// KeptCommunity is a community the caller belongs to and this server keeps.
type KeptCommunity struct {
	store.KeptFor
	CanLead   bool
	LeadParam string
	// The server that leads it now, if not the one it is copied from.
	MovedTo *federation.Card
}

func (s *Backups) Kept(ctx context.Context, p Principal) ([]KeptCommunity, error) {
	rows, err := s.db.KeptFor(ctx, p.User.TgID)
	if err != nil {
		return nil, err
	}
	key, _, err := s.Self(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeptCommunity, 0, len(rows))
	for _, r := range rows {
		k := KeptCommunity{KeptFor: r}
		if r.Status == store.LinkConnected {
			k.CanLead = s.cfg.BotID != 0 && r.CopiedAt != nil && (r.Role == store.RoleOwner || r.Rescuer)
			k.LeadParam = startParam("lead", r.CommunityUID, publicKey(key), r.Term+1)
			if r.Lead != nil {
				if lead, card, err := parseLead(r.Lead); err == nil && lead.Term > 0 {
					k.MovedTo = &card
				}
			}
		}
		out = append(out, k)
	}
	return out, nil
}

func parseLead(raw []byte) (Lead, federation.Card, error) {
	var l Lead
	if err := json.Unmarshal(raw, &l); err != nil {
		return l, federation.Card{}, fmt.Errorf("lead: %w", err)
	}
	card, err := l.Server.Open()
	return l, card, err
}

// TakeLead makes this server the main one of a community it keeps.
func (s *Backups) TakeLead(ctx context.Context, p Principal, linkID int64, initData string) (int64, error) {
	person, err := s.db.KeptPerson(ctx, linkID, p.User.TgID)
	if err != nil {
		return 0, unwrapNotFound(err)
	}
	if person.Status != store.StatusActive {
		return 0, ErrNotFound
	}
	byOwner := person.Role == store.RoleOwner
	if !byOwner && !person.Rescuer {
		return 0, ErrForbidden
	}
	l, err := s.db.BackupLink(ctx, linkID, false)
	if err != nil {
		return 0, unwrapNotFound(err)
	}
	if l.Status != store.LinkConnected {
		return 0, ErrConflict
	}
	key, card, err := s.Self(ctx)
	if err != nil {
		return 0, err
	}
	term := l.Term + 1
	if err := s.ownProof(p, initData, startParam("lead", l.CommunityUID, publicKey(key), term)); err != nil {
		return 0, err
	}
	raw, err := s.readItem(ctx, linkID, portable.IndexItem)
	if err != nil {
		return 0, unwrapNotFound(err)
	}
	ix, err := portable.ParseIndex(raw)
	if err != nil {
		return 0, err
	}
	if ix.Community.UID != l.CommunityUID {
		return 0, portable.ErrBadFile
	}
	lead, err := json.Marshal(Lead{Community: l.CommunityUID, Term: term, Server: card, BotID: s.cfg.BotID, InitData: withoutHash(initData)})
	if err != nil {
		return 0, fmt.Errorf("encode lead: %w", err)
	}
	id, err := portable.Found(ctx, s.db, ix, func(tx pgx.Tx, id int64) error {
		if _, err := tx.Exec(ctx, `UPDATE communities SET term = $2, lead = $3, lead_by_owner = $4 WHERE id = $1`, id, term, lead, byOwner); err != nil {
			return fmt.Errorf("record lead: %w", err)
		}
		tag, err := tx.Exec(ctx, `UPDATE backup_links SET status = 'leading', community_id = $2 WHERE id = $1 AND status = 'connected'`, linkID, id)
		if err != nil {
			return fmt.Errorf("record lead: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict // pressed twice
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.logger.InfoContext(ctx, "this server is the main one of a community now", "community", id, "term", term, "by_owner", byOwner)
	// Those who allowed this server go on at once; pictures follow in a minute.
	l.CommunityID = &id
	if err := s.mergeReadable(ctx, l, "person", "chat"); err != nil {
		s.logger.ErrorContext(ctx, "the readable data was not added; the job tries again", "community", id, "error", err)
	}
	// The old main server is probably down; the hourly greeting tells it later.
	s.greetSoon(ctx, l.ServerKey)
	return id, nil
}

func (s *Backups) readItem(ctx context.Context, linkID int64, name string) ([]byte, error) {
	key, err := s.db.CurrentItem(ctx, linkID, name)
	if err != nil {
		return nil, err
	}
	r, _, err := s.blobs.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return data, nil
}

// rememberPeople keeps who is in the community, for signing in and for
// deciding who may switch.
func (s *Backups) rememberPeople(ctx context.Context, linkID int64) error {
	raw, err := s.readItem(ctx, linkID, portable.IndexItem)
	if err != nil {
		return err
	}
	ix, err := portable.ParseIndex(raw)
	if err != nil {
		return err
	}
	tg := map[string]int64{}
	for _, p := range ix.People {
		if p.TgID != nil {
			tg[p.UID] = *p.TgID
		}
	}
	rescuers := map[string]bool{}
	for _, r := range ix.Rescuers {
		rescuers[r.User] = true
	}
	allowed := map[string]bool{}
	for _, uid := range ix.Allowed {
		allowed[uid] = true
	}
	var people []store.KeptPerson
	for _, m := range ix.Members {
		if id, ok := tg[m.User]; ok {
			people = append(people, store.KeptPerson{LinkID: linkID, TgID: id, PersonUID: m.User, Role: m.Role, Status: m.Status, Rescuer: rescuers[m.User], Allowed: allowed[m.User]})
		}
	}
	if err := s.db.RaiseTerm(ctx, linkID, ix.Term); err != nil {
		return err
	}
	return s.db.ReplaceKeptPeople(ctx, linkID, people)
}

// --- Learning about a switch elsewhere

// outranks: a later switch wins; of two with the same number, the owner's.
func outranks(term int64, byOwner bool, curTerm int64, curByOwner bool) bool {
	return term > curTerm || (term == curTerm && byOwner && !curByOwner)
}

// learnLead checks a lead another server passed on and acts on it. Whoever
// passed it on does not matter: only the signatures and our own member list do.
func (s *Backups) learnLead(ctx context.Context, self []byte, raw json.RawMessage) error {
	lead, card, err := parseLead(raw)
	if err != nil {
		return err
	}
	if string(card.Key) == string(self) {
		return nil
	}
	proof, err := tgauth.VerifyProof(lead.InitData, lead.BotID, s.proofKey)
	if err != nil {
		return err
	}
	if lead.Term < 1 || proof.StartParam != startParam("lead", lead.Community, card.Key, lead.Term) || proof.At.After(s.now().Add(time.Minute)) {
		return errors.New("lead: the launch was for something else")
	}
	return s.db.InTx(ctx, func(tx *store.DB) error {
		here, err := tx.LeadershipByUID(ctx, lead.Community, true)
		if errors.Is(err, store.ErrNotFound) {
			return s.noteLead(ctx, tx, lead, proof, raw)
		}
		if err != nil {
			return err
		}
		role, err := tx.RescueRole(ctx, here.CommunityID, proof.UserID)
		if err != nil {
			return err
		}
		// The backup may not have heard yet that they are not the owner any
		// more. Then the new owner decides, however long this server was down.
		former := false
		if role != store.RoleOwner && here.MovedTo == nil {
			if former, err = tx.OwnerChangedSinceCopy(ctx, here.CommunityID, card.Key, &proof.UserID); err != nil {
				return err
			}
		}
		if role == "" && !former {
			return errors.New("lead: made by somebody who may not")
		}
		byOwner := role == store.RoleOwner
		if !outranks(lead.Term, byOwner, here.Term, here.LeadByOwner) {
			return nil
		}
		if err := s.saveCard(ctx, tx, card, lead.Server); err != nil {
			return err
		}
		if here.MovedTo == nil {
			down, err := tx.WasDown(ctx, proof.At, s.now(), minOutage)
			if err != nil {
				return err
			}
			if !down || former {
				return s.claim(ctx, tx, here, store.LeadClaim{CommunityID: here.CommunityID, ServerKey: card.Key, Term: lead.Term, Lead: raw, ByTgID: proof.UserID, ByOwner: byOwner, SignedAt: proof.At}, card.Name)
			}
		}
		s.logger.InfoContext(ctx, "a community has moved to another server", "community", here.CommunityID, "server", card.Name, "term", lead.Term)
		return tx.MoveCommunity(ctx, here.CommunityID, card.Key, lead.Term, raw, byOwner, s.now())
	})
}

// noteLead: this server only keeps the community, or has nothing to do with it.
func (s *Backups) noteLead(ctx context.Context, tx *store.DB, lead Lead, proof tgauth.Proof, raw json.RawMessage) error {
	links, err := tx.KeptByCommunity(ctx, lead.Community)
	if err != nil {
		return err
	}
	for _, l := range links {
		p, err := tx.KeptPerson(ctx, l.ID, proof.UserID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		byOwner := p.Role == store.RoleOwner
		if p.Status == store.StatusActive && (byOwner || p.Rescuer) && outranks(lead.Term, byOwner, l.Term, l.LeadByOwner) {
			return tx.NoteLead(ctx, lead.Community, lead.Term, raw, byOwner)
		}
	}
	return nil
}

// claim asks the owner here, once.
func (s *Backups) claim(ctx context.Context, tx *store.DB, here store.Leadership, c store.LeadClaim, server string) error {
	old, err := tx.LeadClaim(ctx, here.CommunityID)
	if err == nil && !outranks(c.Term, c.ByOwner, old.Term, old.ByOwner) && (old.RefusedAt == nil || string(old.ServerKey) == string(c.ServerKey)) {
		return nil // asked, or refused, already
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := tx.SaveLeadClaim(ctx, c); err != nil {
		return err
	}
	owner, err := tx.CommunityOwner(ctx, here.CommunityID)
	if err != nil {
		return err
	}
	s.logger.WarnContext(ctx, "another server says it leads a community; asking the owner", "community", here.CommunityID, "server", server)
	return notify.Enqueue(ctx, tx.Gorm, owner, notify.LeadClaim, map[string]any{"Community": here.Title, "CommunityID": here.CommunityID, "Server": server},
		fmt.Sprintf("lead_claim:%d:%d:%x", here.CommunityID, c.Term, c.ServerKey[:4]))
}

// Claim is a switch the owner is asked about.
type Claim struct {
	store.LeadClaim
	Server store.Server
	ByName string
	// The other server has not heard of the last change of owner: there, the
	// previous one still is.
	OwnerOutdated bool
}

// ErrNoClaim: there is nothing to decide. It is also an ErrNotFound.
var ErrNoClaim = fmt.Errorf("lead claim: %w", ErrNotFound)

// PendingClaim is for the owner; ErrNoClaim if there is nothing to decide.
func (s *Backups) PendingClaim(ctx context.Context, p Principal, communityID int64) (Claim, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return Claim{}, err
	}
	if !a.owner() {
		return Claim{}, ErrForbidden
	}
	c, err := s.db.LeadClaim(ctx, communityID)
	if errors.Is(err, store.ErrNotFound) {
		return Claim{}, ErrNoClaim
	}
	if err != nil {
		return Claim{}, err
	}
	if c.RefusedAt != nil {
		return Claim{}, ErrNoClaim
	}
	out := Claim{LeadClaim: c}
	if out.Server, err = s.db.ServerByKey(ctx, c.ServerKey); err != nil {
		return Claim{}, err
	}
	if out.OwnerOutdated, err = s.db.OwnerChangedSinceCopy(ctx, communityID, c.ServerKey, nil); err != nil {
		return Claim{}, err
	}
	if u, err := s.db.UserByTgID(ctx, c.ByTgID); err == nil {
		out.ByName = u.DisplayName
	}
	return out, nil
}

// DecideClaim: with the owner's consent the other server leads; otherwise
// the backup is disconnected, since it says something that is not true.
func (s *Backups) DecideClaim(ctx context.Context, p Principal, communityID int64, accept bool) error {
	c, err := s.PendingClaim(ctx, p, communityID)
	if err != nil {
		return err
	}
	now := s.now()
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		if accept {
			return tx.MoveCommunity(ctx, communityID, c.ServerKey, c.Term, c.Lead, c.ByOwner, now)
		}
		c.RefusedAt = &now
		if err := tx.SaveLeadClaim(ctx, c.LeadClaim); err != nil {
			return err
		}
		return tx.DisconnectBackup(ctx, communityID, c.ServerKey, now)
	})
	if err != nil {
		return err
	}
	s.greetSoon(ctx, c.ServerKey)
	return nil
}

// --- After a move

// Moved is where a community went.
type Moved struct {
	Server   store.Server
	At       time.Time
	Uncopied []store.Uncopied // the caller's changes that did not get there
}

// MovedTo returns nil while this server leads the community.
func (s *Backups) MovedTo(ctx context.Context, p Principal, communityID int64) (*Moved, error) {
	if _, _, err := visible(ctx, s.db, communityID, p); err != nil {
		return nil, err
	}
	l, err := s.db.LeadershipByID(ctx, communityID)
	if err != nil || l.MovedTo == nil {
		return nil, unwrapNotFound(err)
	}
	srv, err := s.db.ServerByKey(ctx, l.MovedTo)
	if err != nil {
		return nil, err
	}
	since, err := s.db.LastCopy(ctx, communityID, l.MovedTo)
	if err != nil {
		return nil, err
	}
	mine, err := s.db.Uncopied(ctx, communityID, p.User.ID, since)
	return &Moved{Server: srv, At: *l.MovedAt, Uncopied: mine}, err
}
