package app

import (
	"context"
	"crypto/ed25519"
	"errors"
	"sync"
	"time"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/store"
)

// Acquaintance gives a server no access to anything (FEDERATION §6): it only
// helps people to find where a server is now.
const (
	silentAfter = 90 * 24 * time.Hour
	// A server introduces this many at a time, and gets this many accepted.
	cardsAtOnce  = 200
	maxPerSource = 100
	maxServers   = 1000
	// Every new card costs a request to a server somebody else named.
	probesAtOnce = 10
	greetAtOnce  = 8
	greetFor     = 3 * time.Minute
)

// meet looks at the servers that another one introduces. The card is signed
// by its own server, so the one in between can only leave it out.
func (s *Backups) meet(ctx context.Context, key ed25519.PrivateKey, from store.Server, cards []federation.SignedCard) error {
	all, introduced, err := s.db.CountServers(ctx, from.Key)
	if err != nil {
		return err
	}
	probes := 0
	for _, signed := range cards[:min(len(cards), cardsAtOnce)] {
		card, err := signed.Open()
		if err != nil || !card.Introduce || card.Key.Equal(publicKey(key)) {
			continue
		}
		known, err := s.db.ServerByKey(ctx, card.Key)
		isNew := errors.Is(err, store.ErrNotFound)
		if err != nil && !isNew {
			return err
		}
		if known.BlockedAt != nil || card.Version <= known.CardVersion || (isNew && (all >= maxServers || introduced >= maxPerSource)) {
			continue
		}
		if probes++; probes > probesAtOnce {
			return nil // the rest next time
		}
		if err := s.probe(ctx, key, card); err != nil {
			s.logger.DebugContext(ctx, "an introduced server does not answer", "by", from.Name, "error", err)
			continue
		}
		err = s.db.InTx(ctx, func(tx *store.DB) error {
			if err := s.saveCard(ctx, tx, card, signed); err != nil || !isNew {
				return err
			}
			return tx.SetIntroducedBy(ctx, card.Key, from.Key)
		})
		if err != nil {
			return err
		}
		if isNew {
			all, introduced = all+1, introduced+1
			s.logger.InfoContext(ctx, "a server was introduced", "server", card.Name, "by", from.Name)
		}
	}
	return nil
}

// greetAndMeet exchanges greetings and gets to know the other's acquaintances.
func (s *Backups) greetAndMeet(ctx context.Context, key ed25519.PrivateKey, srv store.Server) {
	in, err := s.exchange(ctx, srv)
	if err == nil {
		err = s.meet(ctx, key, srv, in.Known)
	}
	if err != nil {
		// Expected while the other server is down; the next hour tries again.
		s.logger.WarnContext(ctx, "a known server did not answer", "server", srv.Name, "last_seen", srv.LastSeenAt, "error", err)
	}
}

// greetAcquaintances: only a server that agreed to be introduced shows itself
// to them, or one that has just changed its mind.
func (s *Backups) greetAcquaintances(ctx context.Context, key ed25519.PrivateKey) error {
	id, err := s.identity(ctx)
	if err != nil {
		return err
	}
	if (id.Introduce == nil || !*id.Introduce) && !id.Farewell {
		return nil
	}
	servers, err := s.db.Acquaintances(ctx, s.now().Add(-silentAfter))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, greetFor)
	defer cancel()
	var wg sync.WaitGroup
	slots := make(chan struct{}, greetAtOnce)
	for _, srv := range servers {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			s.greetAndMeet(ctx, key, srv)
		})
	}
	wg.Wait()
	return nil
}

// Announce tells everybody at once when the name, the address or the consent
// to introductions has changed; a job.
func (s *Backups) Announce(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	id, err := s.identity(ctx)
	if err != nil || id.CardVersion <= id.AnnouncedVersion {
		return err
	}
	if err := s.GreetAll(ctx); err != nil {
		return err
	}
	return s.db.Announced(ctx, id.CardVersion)
}

// --- The "Known servers" page

func (s *Backups) KnownServers(ctx context.Context, p Principal) ([]store.KnownServer, error) {
	return s.db.KnownServers(ctx, p.IsAdmin)
}

// SetIntroduce is the admin's decision about this server.
func (s *Backups) SetIntroduce(ctx context.Context, p Principal, on bool) error {
	if !p.IsAdmin {
		return ErrForbidden
	}
	if _, err := s.identity(ctx); err != nil { // creates it if needed
		return err
	}
	return s.db.SetIntroduce(ctx, on)
}

// Block hides a server and stops talking to it. One that keeps or shares a
// community here has to be disconnected first.
func (s *Backups) Block(ctx context.Context, p Principal, key []byte, on bool) error {
	if !p.IsAdmin {
		return ErrForbidden
	}
	if _, err := s.db.ServerByKey(ctx, key); err != nil {
		return unwrapNotFound(err)
	}
	var at *time.Time
	if on {
		now := s.now()
		at = &now
	}
	err := s.db.BlockServer(ctx, key, at)
	if errors.Is(err, store.ErrNotFound) {
		return ErrConflict
	}
	return err
}
