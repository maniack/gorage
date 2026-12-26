package portable

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/maniack/gorage/internal/store"
)

// ParseIndex reads the readable part of a copy.
func ParseIndex(data []byte) (Index, error) {
	var ix Index
	if err := json.Unmarshal(data, &ix); err != nil {
		return ix, fmt.Errorf("%w: %w", ErrBadFile, err)
	}
	if ix.Format > Format {
		return ix, ErrNewerFormat
	}
	if ix.Format < 1 || ix.Community.UID == "" {
		return ix, ErrBadFile
	}
	return ix, nil
}

// Found sets a community up from its index alone, when a backup becomes the
// main server: settings, members, rescuers and the journal. People are
// nameless until they sign in. then runs in the same transaction.
func Found(ctx context.Context, db *store.DB, ix Index, then func(tx pgx.Tx, communityID int64) error) (int64, error) {
	in := &restorer{doc: Document{Community: ix.Community, Members: ix.Members, Journal: ix.Journal}, keys: map[string]string{}}
	for _, p := range ix.People {
		in.doc.Users = append(in.doc.Users, User{UID: p.UID, TgID: p.TgID, DisplayName: AnonymousName, Language: "en", CreatedAt: ix.Community.CreatedAt})
	}
	err := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		in.tx = tx
		if err := in.insert(ctx); err != nil {
			return err
		}
		for _, r := range ix.Rescuers {
			user, err := id(in.users, "user", r.User)
			if err != nil {
				return err
			}
			if err := in.exec(ctx, "rescuer", `INSERT INTO rescuers (community_id, user_id, recipient, key_added_at) VALUES ($1, $2, $3, $4)`,
				in.community, user, r.Recipient, r.KeyAddedAt); err != nil {
				return err
			}
		}
		return then(tx, in.community)
	})
	if err != nil {
		return 0, fmt.Errorf("set up community: %w", err)
	}
	return in.community, nil
}
