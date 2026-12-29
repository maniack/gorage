package app

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/store"
)

// Members are asked at once and reminded twice, within a week.
const (
	askTimes = 3
	askEvery = 3 * 24 * time.Hour
)

// --- The main server: members answer

// Consent is a member's answer to whether a backup may read their data. It is
// recorded here only: no message from a backup can change it.
func (s *Backups) Consent(ctx context.Context, p Principal, linkID int64, allow bool) error {
	l, err := s.db.BackupLink(ctx, linkID, false)
	if err != nil {
		return unwrapNotFound(err)
	}
	if l.Side != store.SideMain || l.CommunityID == nil {
		return ErrNotFound
	}
	a, c, err := visible(ctx, s.db, *l.CommunityID, p)
	if err != nil {
		return err
	}
	if !a.active() {
		return ErrForbidden
	}
	if l.Status != store.LinkConnected || c.MovedTo != nil {
		return ErrConflict
	}
	return s.db.SetConsent(ctx, linkID, *l.CommunityID, p.User.ID, allow, s.now())
}

// Consents are the caller's own answers by link. List has checked access.
func (s *Backups) Consents(ctx context.Context, p Principal, communityID int64) (map[int64]bool, error) {
	return s.db.Consents(ctx, communityID, p.User.ID)
}

// AskMembers asks those who have not answered, newcomers included, and tells
// the rest of the member list; a job.
func (s *Backups) AskMembers(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	questions, err := s.db.UnansweredConsents(ctx, s.now().Add(-askEvery), askTimes)
	if err != nil {
		return err
	}
	for _, q := range questions {
		err := s.db.InTx(ctx, func(tx *store.DB) error {
			if err := tx.CountQuestion(ctx, q, s.now()); err != nil {
				return err
			}
			template := notify.BackupAsk
			if !q.Active {
				template = notify.BackupNotice
			}
			return notify.Enqueue(ctx, tx.Gorm, q.UserID, template, map[string]any{"Community": q.Community, "CommunityID": q.CommunityID, "Server": q.Server},
				fmt.Sprintf("backup_ask:%d:%d:%d", q.LinkID, q.UserID, q.Asked))
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// --- The backup server

// MergeAll finishes adding readable data after a switch; a job.
func (s *Backups) MergeAll(ctx context.Context) error {
	links, err := s.db.UnmergedLinks(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, l := range links {
		err := s.mergeReadable(ctx, l, "person", "chat", "avatar", "photo")
		if err == nil {
			err = s.db.MergeDone(ctx, l.ID, s.now())
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("merge link %d: %w", l.ID, err))
		}
	}
	return errors.Join(errs...)
}

// mergeReadable adds the readable items of these kinds, in this order, to the
// community this server now leads. Repeating it does no harm.
func (s *Backups) mergeReadable(ctx context.Context, l store.BackupLink, kinds ...string) error {
	raw, err := s.readItem(ctx, l.ID, portable.IndexItem)
	if err != nil {
		return err
	}
	ix, err := portable.ParseIndex(raw)
	if err != nil {
		return err
	}
	if len(ix.Allowed) == 0 {
		return nil
	}
	names, err := s.db.CurrentItems(ctx, l.ID)
	if err != nil {
		return err
	}
	merge := portable.NewMerger(s.db, *l.CommunityID, ix)
	photos := map[string]portable.Photo{}
	for _, uid := range ix.Allowed {
		p, err := s.readablePerson(ctx, l, uid)
		if err != nil {
			return err
		}
		if p == nil {
			continue
		}
		for _, ph := range p.Photos {
			photos[ph.UID] = ph
		}
		if slices.Contains(kinds, "person") {
			if err := merge.Person(ctx, *p); err != nil {
				return err
			}
		}
	}
	for _, kind := range kinds {
		for _, name := range names {
			k, uid, _ := strings.Cut(name, ":")
			if k != kind || kind == "person" {
				continue
			}
			if _, known := photos[uid]; kind == "photo" && !known {
				continue // locked
			}
			data, err := s.readable(ctx, l, name)
			if err != nil {
				return err
			}
			if data == nil {
				continue
			}
			switch kind {
			case "chat":
				var c portable.Chat
				if err := json.Unmarshal(data, &c); err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
				err = merge.Chat(ctx, c)
			case "avatar":
				err = s.addPicture(ctx, data, false, func(key string) (bool, error) { return merge.Avatar(ctx, uid, key+".jpg") })
			case "photo":
				err = s.addPicture(ctx, data, true, func(key string) (bool, error) { return merge.Photo(ctx, photos[uid], key) })
			}
			var bad *ValidationError
			if errors.As(err, &bad) {
				s.logger.WarnContext(ctx, "a picture in the copy is damaged", "link", l.ID, "item", name)
				continue
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// readable returns an item's content, or nil if it is locked or gone.
func (s *Backups) readable(ctx context.Context, l store.BackupLink, name string) ([]byte, error) {
	raw, err := s.readItem(ctx, l.ID, name)
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, media.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !portable.Readable(raw) {
		return nil, nil
	}
	data, _, err := portable.CheckOpened(l.CommunityUID, name, raw, ed25519.PublicKey(l.ServerKey))
	return data, err
}

func (s *Backups) readablePerson(ctx context.Context, l store.BackupLink, uid string) (*portable.Person, error) {
	data, err := s.readable(ctx, l, "person:"+uid)
	if err != nil || data == nil {
		return nil, err
	}
	var p portable.Person
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("person %s: %w", uid, err)
	}
	return &p, nil
}

// Mine is what somebody who allowed this server can see here before anybody
// switches: what they sell, and their deals with the other side's contact.
type Mine struct {
	Listings []portable.Listing
	Deals    []MyDeal
}

type MyDeal struct {
	portable.Deal
	Title  string
	Seller bool // the caller sells
	// The other side; empty if they did not allow this server.
	Name     string
	Username *string
}

func (s *Backups) Mine(ctx context.Context, p Principal, linkID int64) (Mine, error) {
	person, err := s.db.KeptPerson(ctx, linkID, p.User.TgID)
	if err != nil {
		return Mine{}, unwrapNotFound(err)
	}
	if person.Status != store.StatusActive {
		return Mine{}, ErrNotFound
	}
	l, err := s.db.BackupLink(ctx, linkID, false)
	if err != nil {
		return Mine{}, unwrapNotFound(err)
	}
	if l.Status != store.LinkConnected {
		return Mine{}, ErrConflict
	}
	if !person.Allowed {
		return Mine{}, ErrForbidden
	}
	me, err := s.readablePerson(ctx, l, person.PersonUID)
	if err != nil {
		return Mine{}, err
	}
	if me == nil {
		return Mine{}, ErrForbidden
	}
	listings := map[string]portable.Listing{}
	for _, x := range slices.Concat(me.Listings, me.Bought) {
		listings[x.UID] = x
	}
	out := Mine{Listings: me.Listings}
	others := map[string]*portable.Person{}
	for _, d := range me.Deals {
		listing := listings[d.Listing]
		deal := MyDeal{Deal: d, Title: listing.Title, Seller: listing.Seller == person.PersonUID}
		other := listing.Seller
		if deal.Seller {
			other = d.Buyer
		}
		o, seen := others[other]
		if !seen {
			if o, err = s.readablePerson(ctx, l, other); err != nil {
				return Mine{}, err
			}
			others[other] = o
		}
		if o != nil {
			deal.Name, deal.Username = o.User.DisplayName, o.User.TgUsername
		}
		out.Deals = append(out.Deals, deal)
	}
	return out, nil
}
