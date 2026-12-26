package devmode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/shopspring/decimal"
	"go.yaml.in/yaml/v3"

	"github.com/maniack/gorage/internal/catalog"
	"github.com/maniack/gorage/internal/fx"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/money"
	"github.com/maniack/gorage/internal/store"
)

// Seed is the dev seed file (deploy/dev/seed.yaml).
type Seed struct {
	Currencies  map[int64]string  `yaml:"currencies"`
	FXRates     map[string]string `yaml:"fx_rates"` // per 1 USD, for runs without a network
	Communities []SeedCommunity   `yaml:"communities"`
	Listings    []SeedListing     `yaml:"listings"`
}

type SeedListing struct {
	Seller      int64    `yaml:"seller"`
	Title       string   `yaml:"title"`
	Description string   `yaml:"description"`
	Category    string   `yaml:"category"`
	Condition   string   `yaml:"condition"`
	PriceType   string   `yaml:"price_type"`
	Price       string   `yaml:"price"`
	Currency    string   `yaml:"currency"`
	Visibility  string   `yaml:"visibility"`  // default communities
	Communities []string `yaml:"communities"` // slugs; default: all of the seller's
	Status      string   `yaml:"status"`      // default active
	Photos      *int     `yaml:"photos"`      // generated placeholder photos; default 1
}

type SeedCommunity struct {
	Slug         string       `yaml:"slug"`
	Title        string       `yaml:"title"`
	Description  string       `yaml:"description"`
	InvitePolicy string       `yaml:"invite_policy"`
	Owner        int64        `yaml:"owner"`
	Members      []SeedMember `yaml:"members"`
}

type SeedMember struct {
	TgID      int64  `yaml:"tg_id"`
	InvitedBy int64  `yaml:"invited_by"`
	Role      string `yaml:"role"`   // default member
	Status    string `yaml:"status"` // default active
}

// LoadSeed reads a seed file and checks it against the dev users.
func LoadSeed(path string, users Users) (Seed, error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied path, dev mode only
	if err != nil {
		return Seed{}, fmt.Errorf("read seed file: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var s Seed
	if err := dec.Decode(&s); err != nil && !errors.Is(err, io.EOF) {
		return Seed{}, fmt.Errorf("parse seed file %s: %w", path, err)
	}
	if err := s.validate(users); err != nil {
		return Seed{}, fmt.Errorf("seed file %s: %w", path, err)
	}
	return s, nil
}

func (s *Seed) validate(users Users) error {
	var errs []error
	known := func(tg int64) bool { _, ok := users.Find(tg); return ok }
	for tg, cur := range s.Currencies {
		if !known(tg) {
			errs = append(errs, fmt.Errorf("currencies: %d is not a dev user", tg))
		}
		if !money.IsCurrency(cur) {
			errs = append(errs, fmt.Errorf("currencies: %q is not a currency code", cur))
		}
	}
	for code, rate := range s.FXRates {
		if d, err := decimal.NewFromString(rate); err != nil || !d.IsPositive() || !money.IsCurrency(code) {
			errs = append(errs, fmt.Errorf("fx_rates: %s: %q is not a rate of a known currency", code, rate))
		}
	}
	slugs := map[string]bool{}
	for i := range s.Communities {
		c := &s.Communities[i]
		where := fmt.Sprintf("communities[%d] (%s)", i, c.Slug)
		if c.Slug == "" || slugs[c.Slug] {
			errs = append(errs, fmt.Errorf("%s: slug missing or duplicate", where))
		}
		slugs[c.Slug] = true
		if !known(c.Owner) {
			errs = append(errs, fmt.Errorf("%s: owner %d is not a dev user", where, c.Owner))
		}
		in := []int64{c.Owner}
		for j := range c.Members {
			m := &c.Members[j]
			if m.Role == "" {
				m.Role = store.RoleMember
			}
			if m.Status == "" {
				m.Status = store.StatusActive
			}
			switch {
			case !known(m.TgID):
				errs = append(errs, fmt.Errorf("%s: member %d is not a dev user", where, m.TgID))
			case slices.Contains(in, m.TgID):
				errs = append(errs, fmt.Errorf("%s: member %d listed twice or is the owner", where, m.TgID))
			case !slices.Contains(in, m.InvitedBy):
				errs = append(errs, fmt.Errorf("%s: member %d invited by %d, who is not listed above", where, m.TgID, m.InvitedBy))
			case m.Role != store.RoleMember && m.Role != store.RoleModerator:
				errs = append(errs, fmt.Errorf("%s: member %d: role must be member or moderator", where, m.TgID))
			case !slices.Contains([]string{store.StatusActive, store.StatusPending, store.StatusSuspended}, m.Status):
				errs = append(errs, fmt.Errorf("%s: member %d: bad status %q", where, m.TgID, m.Status))
			}
			in = append(in, m.TgID)
		}
	}
	errs = append(errs, s.validateListings(users)...)
	return errors.Join(errs...)
}

func (s *Seed) validateListings(users Users) []error {
	var errs []error
	members := map[string][]int64{} // slug → active members incl. owner
	for _, c := range s.Communities {
		members[c.Slug] = append(members[c.Slug], c.Owner)
		for _, m := range c.Members {
			if m.Status == store.StatusActive {
				members[c.Slug] = append(members[c.Slug], m.TgID)
			}
		}
	}
	for i := range s.Listings {
		l := &s.Listings[i]
		where := fmt.Sprintf("listings[%d] (%s)", i, l.Title)
		if l.Visibility == "" {
			l.Visibility = store.VisibilityCommunities
		}
		if l.Status == "" {
			l.Status = store.ListingActive
		}
		if _, ok := users.Find(l.Seller); !ok {
			errs = append(errs, fmt.Errorf("%s: seller %d is not a dev user", where, l.Seller))
		}
		if l.Title == "" || !catalog.IsCategory(l.Category) || !catalog.IsCondition(l.Condition) {
			errs = append(errs, fmt.Errorf("%s: title, category or condition is invalid", where))
		}
		if (l.PriceType == "free") != (l.Price == "") || (l.Price != "" && !money.IsCurrency(l.Currency)) {
			errs = append(errs, fmt.Errorf("%s: free listings have no price; others need price and currency", where))
		}
		if l.Price != "" {
			if _, err := decimal.NewFromString(l.Price); err != nil {
				errs = append(errs, fmt.Errorf("%s: price %q is not a decimal", where, l.Price))
			}
		}
		for _, slug := range l.Communities {
			if !slices.Contains(members[slug], l.Seller) {
				errs = append(errs, fmt.Errorf("%s: seller is not an active member of %s", where, slug))
			}
		}
	}
	return errs
}

// Apply writes users, currencies, communities, memberships and listings in
// one transaction, and placeholder photos for listings that have none.
// Running it again converges to the same state.
// Static rates never replace fetched ones, and are dated so that a server
// with a network refreshes them at once.
func Apply(ctx context.Context, db *store.DB, blobs *media.Store, users Users, s Seed) error {
	return db.InTx(ctx, func(tx *store.DB) error {
		rates := map[string]decimal.Decimal{}
		for code, rate := range s.FXRates {
			rates[code] = decimal.RequireFromString(rate)
		}
		if err := tx.SaveFXRates(ctx, fx.Base, rates, time.Now().UTC().Add(-fx.RefreshAfter)); err != nil {
			return err
		}
		ids := map[int64]int64{} // tg_id → user id
		for _, u := range users {
			row, err := tx.UpsertTelegramUser(ctx, store.TelegramProfile{
				TgID: u.TgID, Username: optional(u.Username), DisplayName: u.DisplayName, Language: u.Language, NameCustom: true,
			})
			if err != nil {
				return err
			}
			ids[u.TgID] = row.ID
			if cur, ok := s.Currencies[u.TgID]; ok {
				if _, err := tx.UpdateUserSettings(ctx, row.ID, store.UserSettings{PreferredCurrency: &cur}); err != nil {
					return err
				}
			}
		}
		for _, sc := range s.Communities {
			c, err := tx.UpsertCommunityBySlug(ctx, store.Community{
				Slug: sc.Slug, Title: sc.Title, Description: sc.Description, InvitePolicy: sc.InvitePolicy, CreatedBy: ids[sc.Owner],
			})
			if err != nil {
				return err
			}
			if err := tx.UpsertMembership(ctx, store.Membership{CommunityID: c.ID, UserID: ids[sc.Owner], Role: store.RoleOwner, Status: store.StatusActive}); err != nil {
				return err
			}
			for _, m := range sc.Members {
				by := ids[m.InvitedBy]
				if err := tx.UpsertMembership(ctx, store.Membership{CommunityID: c.ID, UserID: ids[m.TgID], Role: m.Role, Status: m.Status, InvitedBy: &by}); err != nil {
					return err
				}
			}
		}
		return applyListings(ctx, tx, blobs, ids, s.Listings)
	})
}

func applyListings(ctx context.Context, tx *store.DB, blobs *media.Store, ids map[int64]int64, listings []SeedListing) error {
	slugIDs := map[string]int64{}
	// Spread publication times over the last days so the feed order looks
	// real: the first listing in the file is the oldest.
	now := time.Now().UTC().Truncate(time.Minute)
	for i, sl := range listings {
		at := now.Add(-time.Duration(len(listings)-i) * 3 * time.Hour)
		seller := ids[sl.Seller]
		mine, err := tx.ActiveCommunityIDs(ctx, seller)
		if err != nil {
			return err
		}
		communities := mine
		if sl.Visibility == store.VisibilityInstance {
			communities = nil
		} else if len(sl.Communities) > 0 {
			communities = nil
			for _, slug := range sl.Communities {
				if _, ok := slugIDs[slug]; !ok {
					c, err := tx.CommunityBySlug(ctx, slug)
					if err != nil {
						return err
					}
					slugIDs[slug] = c.ID
				}
				communities = append(communities, slugIDs[slug])
			}
		}
		l := store.Listing{
			SellerID: seller, Title: sl.Title, Description: sl.Description, Category: sl.Category, Condition: sl.Condition,
			PriceType: sl.PriceType, Visibility: sl.Visibility, Status: sl.Status,
			CreatedAt: at, UpdatedAt: at, BumpedAt: at,
		}
		if sl.Price != "" {
			l.PriceAmount = decimal.NewNullDecimal(decimal.RequireFromString(sl.Price))
			cur := sl.Currency
			l.Currency = &cur
		}
		saved, err := tx.UpsertListingByTitle(ctx, l, communities)
		if err != nil {
			return err
		}
		want := 1
		if sl.Photos != nil {
			want = *sl.Photos
		}
		if err := seedPhotos(ctx, tx, blobs, saved, want); err != nil {
			return err
		}
	}
	return nil
}

// seedPhotos adds generated photos to a listing that has none yet, through
// the same processing as real uploads.
func seedPhotos(ctx context.Context, tx *store.DB, blobs *media.Store, l store.Listing, n int) error {
	existing, err := tx.Photos(ctx, l.ID)
	if err != nil || len(existing) > 0 || n == 0 {
		return err
	}
	for i := range min(n, store.MaxPhotos) {
		raw, err := Placeholder(l.Title, i)
		if err != nil {
			return err
		}
		img, err := media.Process(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("seed photo for %q: %w", l.Title, err)
		}
		key := fmt.Sprintf("photos/%d/seed-%d", l.ID, i)
		for size, data := range map[string][]byte{"thumb": img.Thumb, "full": img.Full} {
			if err := blobs.Put(ctx, key+"/"+size+".jpg", data); err != nil {
				return err
			}
		}
		if _, err := tx.AddPhoto(ctx, store.Photo{ListingID: l.ID, BlobKey: key, Width: img.Width, Height: img.Height, Phash: img.Hash, CreatedAt: l.CreatedAt}); err != nil {
			return err
		}
	}
	return nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
