package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/store"
)

// --- The backup server: its instance admin

// ServerBackups is what an instance admin manages.
type ServerBackups struct {
	ReplyCode string                // this server's, in case it was not passed on
	Kept      []store.BackupLinkRow // communities kept here for other servers
	Requested []store.BackupLinkRow // owners here who ask for a backup
	Introduce *bool                 // may others be told about this server; nil: not decided
}

func (s *Backups) ForServer(ctx context.Context, p Principal) (ServerBackups, error) {
	if !p.IsAdmin {
		return ServerBackups{}, ErrForbidden
	}
	kept, err := s.db.KeptBackups(ctx)
	if err != nil {
		return ServerBackups{}, err
	}
	requested, err := s.db.RequestedBackups(ctx)
	if err != nil {
		return ServerBackups{}, err
	}
	key, _, err := s.Self(ctx)
	if err != nil {
		return ServerBackups{}, err
	}
	id, err := s.identity(ctx)
	if err != nil {
		return ServerBackups{}, err
	}
	return ServerBackups{ReplyCode: federation.Fingerprint(publicKey(key)), Kept: kept, Requested: requested, Introduce: id.Introduce}, nil
}

// Offer is what the admin agrees to.
type Offer struct {
	CommunityTitle string
	Members        int
	Server         federation.Card
	ReplyCode      string // only after accepting
}

type pairRequest struct {
	Secret []byte                `json:"secret"`
	Card   federation.SignedCard `json:"card"`
	Accept bool                  `json:"accept"`
}

type pairResponse struct {
	Card         federation.SignedCard `json:"card"`
	CommunityUID string                `json:"community_uid"`
	Title        string                `json:"title"`
	Members      int                   `json:"members"`
}

// Accept uses a pairing code: first to show what it is about, then, with
// accept, to agree.
func (s *Backups) Accept(ctx context.Context, p Principal, code string, accept bool) (Offer, error) {
	if !p.IsAdmin {
		return Offer{}, ErrForbidden
	}
	inv, err := federation.ParseInvitation(code)
	if err != nil {
		return Offer{}, invalid("code", err.Error())
	}
	key, card, err := s.Self(ctx)
	if err != nil {
		return Offer{}, err
	}
	if inv.Key.Equal(publicKey(key)) {
		return Offer{}, invalid("code", "this code was made on this very server; enter it on the other one")
	}
	var resp pairResponse
	if err := s.client.Post(ctx, key, inv.URL, inv.Key, PathPair, pairRequest{Secret: inv.Secret, Card: card, Accept: accept}, &resp); err != nil {
		var refusal *federation.Refusal
		switch {
		case errors.As(err, &refusal) && refusal.Status == http.StatusNotFound:
			return Offer{}, invalid("code", "the code has expired or has been used; ask for a new one")
		case errors.As(err, &refusal) && refusal.Status == http.StatusFailedDependency:
			return Offer{}, invalid("code", "the other server cannot reach this one at "+s.cfg.URL)
		}
		s.logger.WarnContext(ctx, "pairing failed", "error", err)
		return Offer{}, ErrServerUnreachable
	}
	main, err := resp.Card.Open()
	if err != nil || !main.Key.Equal(inv.Key) {
		return Offer{}, ErrServerUnreachable
	}
	if here, err := s.db.CommunityExists(ctx, resp.CommunityUID); err != nil {
		return Offer{}, err
	} else if here {
		return Offer{}, invalid("code", "this server has or had this community itself")
	}
	offer := Offer{CommunityTitle: resp.Title, Members: resp.Members, Server: main}
	if !accept {
		return offer, nil
	}
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		if err := s.saveCard(ctx, tx, main, resp.Card); err != nil {
			return err
		}
		live, err := tx.LiveLinks(ctx, main.Key, true)
		if err != nil {
			return err
		}
		for _, l := range live {
			if l.Side == store.SideBackup && l.CommunityUID == resp.CommunityUID {
				return nil // the same code again
			}
		}
		_, err = tx.CreateBackupLink(ctx, store.BackupLink{Side: store.SideBackup, CommunityUID: resp.CommunityUID, CommunityTitle: resp.Title,
			ServerKey: main.Key, Status: store.LinkAccepted, CreatedAt: s.now()})
		return err
	})
	if err != nil {
		return Offer{}, err
	}
	offer.ReplyCode = federation.Fingerprint(publicKey(key))
	return offer, nil
}

func (s *Backups) saveCard(ctx context.Context, db *store.DB, c federation.Card, signed federation.SignedCard) error {
	raw, err := json.Marshal(signed)
	if err != nil {
		return fmt.Errorf("encode card: %w", err)
	}
	return db.SaveServer(ctx, store.Server{Key: c.Key, Name: c.Name, URL: c.URL, CardVersion: c.Version, Card: raw, Introduce: c.Introduce, LastSeenAt: s.now()})
}
