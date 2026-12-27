package app

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/store"
)

// --- What other servers ask

// ErrRefuse carries the HTTP status another server gets.
type ErrRefuse struct{ Status int }

func (e *ErrRefuse) Error() string { return "refused: " + http.StatusText(e.Status) }

func refuse(status int) error { return &ErrRefuse{Status: status} }

// Receive answers an authenticated request from the server with key from.
func (s *Backups) Receive(ctx context.Context, from ed25519.PublicKey, path string, body []byte) (any, error) {
	switch path {
	case PathCard:
		_, card, err := s.Self(ctx)
		return card, err
	case PathPair:
		var in pairRequest
		if json.Unmarshal(body, &in) != nil {
			return nil, refuse(http.StatusBadRequest)
		}
		return s.receivePair(ctx, from, in)
	case PathHello:
		var in hello
		if json.Unmarshal(body, &in) != nil {
			return nil, refuse(http.StatusBadRequest)
		}
		return s.receiveHello(ctx, from, in)
	case PathCopy:
		var in copyRequest
		if json.Unmarshal(body, &in) != nil {
			return nil, refuse(http.StatusBadRequest)
		}
		return s.receiveCopy(ctx, from, in)
	}
	return nil, refuse(http.StatusNotFound)
}

func (s *Backups) receivePair(ctx context.Context, from ed25519.PublicKey, in pairRequest) (pairResponse, error) {
	card, err := in.Card.Open()
	if err != nil || !card.Key.Equal(from) {
		return pairResponse{}, refuse(http.StatusBadRequest)
	}
	if known, err := s.db.ServerByKey(ctx, from); err == nil && known.BlockedAt != nil {
		return pairResponse{}, refuse(http.StatusForbidden)
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return pairResponse{}, err
	}
	// Before anything slow: only the holder of a live code may make this
	// server connect anywhere.
	check := func(l store.BackupLink) error {
		usable := l.Status == store.LinkApproved || (l.Status == store.LinkOffered && from.Equal(ed25519.PublicKey(l.ServerKey)))
		if !usable || l.SecretExpires == nil || !s.now().Before(*l.SecretExpires) {
			return refuse(http.StatusNotFound)
		}
		return nil
	}
	find := func(tx *store.DB) (store.BackupLink, error) {
		l, err := tx.BackupLinkBySecret(ctx, secretHash(in.Secret))
		if errors.Is(err, store.ErrNotFound) {
			return l, refuse(http.StatusNotFound)
		}
		if err != nil {
			return l, err
		}
		return l, check(l)
	}
	var link store.BackupLink
	if err := s.db.InTx(ctx, func(tx *store.DB) (err error) { link, err = find(tx); return err }); err != nil {
		return pairResponse{}, err
	}
	key, self, err := s.Self(ctx)
	if err != nil {
		return pairResponse{}, err
	}
	if err := s.probe(ctx, key, card); err != nil {
		s.logger.WarnContext(ctx, "the server that wants to pair is not reachable", "error", err)
		return pairResponse{}, refuse(http.StatusFailedDependency)
	}
	members, err := s.db.MemberCount(ctx, *link.CommunityID)
	if err != nil {
		return pairResponse{}, err
	}
	if in.Accept {
		err := s.db.InTx(ctx, func(tx *store.DB) error {
			l, err := find(tx) // again: time has passed
			if err != nil {
				return err
			}
			if err := s.saveCard(ctx, tx, card, in.Card); err != nil {
				return err
			}
			l.Status, l.ServerKey = store.LinkOffered, from
			return tx.SaveBackupLink(ctx, l)
		})
		if errors.Is(err, store.ErrDuplicate) {
			return pairResponse{}, refuse(http.StatusNotFound) // already a backup of this community
		}
		if err != nil {
			return pairResponse{}, err
		}
	}
	return pairResponse{Card: self, CommunityUID: link.CommunityUID, Title: link.CommunityTitle, Members: members}, nil
}

// probe checks that the card's address answers with the card's key.
func (s *Backups) probe(ctx context.Context, key ed25519.PrivateKey, c federation.Card) error {
	var got federation.SignedCard
	return s.client.Post(ctx, key, c.URL, c.Key, PathCard, struct{}{}, &got)
}

// hello is all that connected servers tell each other regularly: where they
// are and which links they consider alive. A link the other side no longer
// lists is over, so a message lost earlier is made up for by the next one.
type hello struct {
	Card  federation.SignedCard `json:"card"`
	Links []helloLink           `json:"links"`
	// Proofs of who leads the communities we share, passed on as they are.
	Leads []json.RawMessage `json:"leads,omitempty"`
	Bot   string            `json:"bot,omitempty"` // its username
	// In the answer: other servers that agreed to be introduced.
	Known []federation.SignedCard `json:"known,omitempty"`
}

type helloLink struct {
	Community string `json:"community"`
	Side      string `json:"side"`
	Status    string `json:"status"`
}

func (s *Backups) receiveHello(ctx context.Context, from ed25519.PublicKey, in hello) (hello, error) {
	known, err := s.db.ServerByKey(ctx, from)
	if errors.Is(err, store.ErrNotFound) {
		return hello{}, refuse(http.StatusForbidden)
	}
	if err != nil {
		return hello{}, err
	}
	if known.BlockedAt != nil {
		return hello{}, refuse(http.StatusForbidden)
	}
	key, _, err := s.Self(ctx)
	if err != nil {
		return hello{}, err
	}
	if err := s.learn(ctx, key, known, in); err != nil {
		return hello{}, err
	}
	out, err := s.hello(ctx, from)
	if err != nil {
		return hello{}, err
	}
	cards, err := s.db.CardsToIntroduce(ctx, from, s.now().Add(-silentAfter), cardsAtOnce)
	if err != nil {
		return hello{}, err
	}
	for _, raw := range cards {
		var c federation.SignedCard
		if err := json.Unmarshal(raw, &c); err != nil {
			return hello{}, fmt.Errorf("stored card: %w", err)
		}
		out.Known = append(out.Known, c)
	}
	return out, nil
}

func (s *Backups) hello(ctx context.Context, to []byte) (hello, error) {
	_, card, err := s.Self(ctx)
	if err != nil {
		return hello{}, err
	}
	links, err := s.db.LiveLinks(ctx, to, false)
	if err != nil {
		return hello{}, err
	}
	out := hello{Card: card, Links: []helloLink{}, Bot: s.cfg.BotName}
	for _, l := range links {
		out.Links = append(out.Links, helloLink{Community: l.CommunityUID, Side: l.Side, Status: l.Status})
	}
	refused, err := s.db.RefusedLeads(ctx, to)
	if err != nil {
		return hello{}, err
	}
	for _, uid := range refused {
		out.Links = append(out.Links, helloLink{Community: uid, Side: store.SideMain, Status: leadRefused})
	}
	out.Leads, err = s.db.LeadsFor(ctx, to)
	return out, err
}

// botName: it ends up in links people press.
var botName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)

// leadRefused: the owner told us that the other server does not lead.
const leadRefused = "refused"

// learn applies what a known server said about itself and our links.
func (s *Backups) learn(ctx context.Context, key ed25519.PrivateKey, known store.Server, in hello) error {
	card, err := in.Card.Open()
	if err != nil || !card.Key.Equal(ed25519.PublicKey(known.Key)) {
		return refuse(http.StatusBadRequest)
	}
	if card.Version > known.CardVersion && card.URL != known.URL {
		// A new address counts once the same key answers there.
		if err := s.probe(ctx, key, card); err != nil {
			s.logger.WarnContext(ctx, "a server announced an address where it does not answer", "server", known.Name, "error", err)
			return refuse(http.StatusFailedDependency)
		}
		s.logger.InfoContext(ctx, "a server has moved", "server", card.Name)
	}
	theirs := map[helloLink]bool{}
	for _, l := range in.Links {
		theirs[l] = true
	}
	now := s.now()
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		if err := s.saveCard(ctx, tx, card, in.Card); err != nil {
			return err
		}
		var bot *string
		if botName.MatchString(in.Bot) {
			bot = &in.Bot
		}
		if err := tx.SetServerBot(ctx, known.Key, bot); err != nil {
			return err
		}
		ours, err := tx.LiveLinks(ctx, known.Key, true)
		if err != nil {
			return err
		}
		for _, l := range ours {
			has := func(side, status string) bool { return theirs[helloLink{l.CommunityUID, side, status}] }
			before := l.Status
			switch {
			case l.Status == store.LinkLeading && has(store.SideMain, leadRefused):
				s.logger.WarnContext(ctx, "the owner refused the switch; stepping down", "server", card.Name)
				if err := tx.StepDown(ctx, l, now); err != nil {
					return err
				}
				continue
			case l.Status == store.LinkLeading || l.Status == store.LinkMoved:
				// Settled, whatever a server restored from an old backup says.
			case l.Side == store.SideBackup && has(store.SideMain, store.LinkConnected):
				if l.Status != store.LinkConnected {
					l.Status, l.ConnectedAt = store.LinkConnected, &now
				}
			case l.Side == store.SideBackup && has(store.SideMain, store.LinkOffered):
				// The owner has not entered the reply code yet, or this was
				// sent just before they did.
			case l.Side == store.SideMain && (l.Status == store.LinkOffered || has(store.SideBackup, store.LinkAccepted) || has(store.SideBackup, store.LinkConnected) || has(store.SideBackup, store.LinkLeading)):
			default:
				l.Status, l.DisconnectedAt = store.LinkDisconnected, &now
			}
			if l.Status == before {
				continue
			}
			s.logger.InfoContext(ctx, "backup link changed", "side", l.Side, "status", l.Status, "server", card.Name)
			if err := tx.SaveBackupLink(ctx, l); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, raw := range in.Leads {
		if err := s.learnLead(ctx, publicKey(key), raw); err != nil {
			// One bad proof must not hide the others.
			s.logger.WarnContext(ctx, "a switch was not accepted", "from", card.Name, "error", err)
		}
	}
	return nil
}

// GreetAll says hello to every connected server, then to acquaintances; an
// hourly job.
func (s *Backups) GreetAll(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	servers, err := s.db.LinkedServers(ctx)
	if err != nil {
		return err
	}
	key, _, err := s.Self(ctx)
	if err != nil {
		return err
	}
	for _, srv := range servers {
		s.greetAndMeet(ctx, key, srv)
	}
	return s.greetAcquaintances(ctx, key)
}

// greetSoon passes a change on at once; if that fails, the hourly job will.
func (s *Backups) greetSoon(ctx context.Context, peer []byte) {
	if peer == nil {
		return
	}
	srv, err := s.db.ServerByKey(ctx, peer)
	if err == nil {
		err = s.greet(ctx, srv)
	}
	if err != nil {
		s.logger.WarnContext(ctx, "the other server will be told later", "server", srv.Name, "error", err)
	}
}

func (s *Backups) greet(ctx context.Context, srv store.Server) error {
	_, err := s.exchange(ctx, srv)
	return err
}

func (s *Backups) exchange(ctx context.Context, srv store.Server) (hello, error) {
	key, _, err := s.Self(ctx)
	if err != nil {
		return hello{}, err
	}
	out, err := s.hello(ctx, srv.Key)
	if err != nil {
		return hello{}, err
	}
	var in hello
	if err := s.client.Post(ctx, key, srv.URL, srv.Key, PathHello, out, &in); err != nil {
		return hello{}, err
	}
	return in, s.learn(ctx, key, srv, in)
}
