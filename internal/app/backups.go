package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
	tgauth "github.com/maniack/gorage/internal/telegram/auth"
)

const (
	// PairingTTL is how long a pairing code works.
	PairingTTL = time.Hour

	DefaultCopyEvery   = time.Hour
	DefaultMaxCopySize = 5 << 30
)

// Paths of the endpoints servers call on each other.
const (
	PathCard  = "/federation/v1/card"
	PathPair  = "/federation/v1/pair"
	PathHello = "/federation/v1/hello"
	PathCopy  = "/federation/v1/copy"
)

// ServerConfig is how other servers and people see this one.
type ServerConfig struct {
	Name string // default: the host of URL
	URL  string // the public origin; without it there is no federation
	// CopyEvery is how often backups of this server's communities are renewed.
	CopyEvery time.Duration
	// MaxCopySize is how many bytes one community of another server may take here.
	MaxCopySize int64
	// BotID is the number in the bot's token; 0 without a bot. Switching
	// needs one: it is Telegram that proves who did it.
	BotID int64
	// BotName is the bot's username, for people who come from other servers.
	BotName string
}

// Backups connects communities with backup servers (FEDERATION §3, §6).
type Backups struct {
	db     *store.DB
	blobs  *media.Store
	client *federation.Client
	cfg    ServerConfig
	logger *slog.Logger
	now    func() time.Time
	// Telegram's key, except in tests.
	proofKey ed25519.PublicKey
}

func NewBackups(db *store.DB, blobs *media.Store, client *federation.Client, cfg ServerConfig, logger *slog.Logger) *Backups {
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	if u, err := url.Parse(cfg.URL); err == nil && cfg.Name == "" {
		cfg.Name = u.Hostname()
	}
	if cfg.CopyEvery <= 0 {
		cfg.CopyEvery = DefaultCopyEvery
	}
	if cfg.MaxCopySize <= 0 {
		cfg.MaxCopySize = DefaultMaxCopySize
	}
	return &Backups{db: db, blobs: blobs, client: client, cfg: cfg, logger: logger, proofKey: tgauth.TelegramKey, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (s *Backups) SetClock(now func() time.Time) { s.now = now }

// SetProofKey replaces Telegram's key; for tests.
func (s *Backups) SetProofKey(key ed25519.PublicKey) { s.proofKey = key }

// SetBotID replaces the bot; for tests.
func (s *Backups) SetBotID(id int64) { s.cfg.BotID = id }

func (s *Backups) Enabled() bool { return s.cfg.URL != "" }

// Self returns this server's key and signed card.
func (s *Backups) Self(ctx context.Context) (ed25519.PrivateKey, federation.SignedCard, error) {
	id, err := s.identity(ctx)
	if err != nil {
		return nil, federation.SignedCard{}, err
	}
	key := ed25519.NewKeyFromSeed(id.PrivateKey)
	card, err := federation.Card{Key: publicKey(key), Name: id.Name, URL: id.URL, Version: id.CardVersion, Introduce: id.Introduce != nil && *id.Introduce}.Sign(key)
	return key, card, err
}

func (s *Backups) identity(ctx context.Context) (store.ServerIdentity, error) {
	seed := make([]byte, ed25519.SeedSize)
	_, _ = rand.Read(seed) // crypto/rand.Read never returns an error
	return s.db.EnsureIdentity(ctx, seed, s.cfg.Name, s.cfg.URL)
}

func publicKey(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

// --- The main server: the community's owner and the instance admin

// List returns a community's backups: all of them for the owner and admins,
// for other active members the connected ones, since that is where their
// data goes.
func (s *Backups) List(ctx context.Context, p Principal, communityID int64) ([]store.BackupLinkRow, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return nil, err
	}
	if !a.active() && !a.admin {
		return nil, ErrForbidden
	}
	rows, err := s.db.CommunityBackups(ctx, communityID)
	if err != nil || a.owner() || a.admin {
		return rows, err
	}
	var out []store.BackupLinkRow
	for _, r := range rows {
		if r.Status == store.LinkConnected {
			out = append(out, r)
		}
	}
	return out, nil
}

// Request asks for a backup server; an owner who is also the admin needs no
// second approval.
func (s *Backups) Request(ctx context.Context, p Principal, communityID int64) (store.BackupLinkRow, error) {
	a, c, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return store.BackupLinkRow{}, err
	}
	if !a.owner() {
		return store.BackupLinkRow{}, ErrForbidden
	}
	rows, err := s.db.CommunityBackups(ctx, communityID)
	if err != nil {
		return store.BackupLinkRow{}, err
	}
	for _, r := range rows {
		if r.Status == store.LinkRequested || r.Status == store.LinkApproved || r.Status == store.LinkOffered {
			return store.BackupLinkRow{}, ErrConflict // finish that one first
		}
	}
	if c.MovedTo != nil {
		return store.BackupLinkRow{}, ErrConflict
	}
	uid, err := s.db.CommunityUID(ctx, communityID)
	if err != nil {
		return store.BackupLinkRow{}, err
	}
	status := store.LinkRequested
	if a.admin {
		status = store.LinkApproved
	}
	l, err := s.db.CreateBackupLink(ctx, store.BackupLink{Side: store.SideMain, CommunityID: &c.ID, CommunityUID: uid, CommunityTitle: c.Title, Status: status, CreatedAt: s.now()})
	if err != nil {
		return store.BackupLinkRow{}, err
	}
	return s.db.BackupLinkRow(ctx, l.ID)
}

// Approve is the admin's consent: it is their server that sends the data out.
func (s *Backups) Approve(ctx context.Context, p Principal, id int64) (store.BackupLinkRow, error) {
	if !p.IsAdmin {
		return store.BackupLinkRow{}, s.hidden(ctx, p, id)
	}
	err := s.change(ctx, id, func(l *store.BackupLink) error {
		if l.Status != store.LinkRequested {
			return ErrConflict
		}
		l.Status = store.LinkApproved
		return nil
	})
	if err != nil {
		return store.BackupLinkRow{}, err
	}
	return s.db.BackupLinkRow(ctx, id)
}

// Code makes a one-time pairing code, replacing an earlier one and whoever
// answered it.
func (s *Backups) Code(ctx context.Context, p Principal, id int64) (string, time.Time, error) {
	if err := s.ownerOf(ctx, p, id); err != nil {
		return "", time.Time{}, err
	}
	key, _, err := s.Self(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	secret := make([]byte, federation.SecretSize)
	_, _ = rand.Read(secret) // crypto/rand.Read never returns an error
	expires := s.now().Add(PairingTTL)
	err = s.change(ctx, id, func(l *store.BackupLink) error {
		if l.Status != store.LinkApproved && l.Status != store.LinkOffered {
			return ErrConflict
		}
		l.Status, l.ServerKey, l.SecretHash, l.SecretExpires = store.LinkApproved, nil, secretHash(secret), &expires
		return nil
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return federation.Invitation{URL: s.cfg.URL, Key: publicKey(key), Secret: secret}.String(), expires, nil
}

func secretHash(secret []byte) []byte {
	h := sha256.Sum256(secret)
	return h[:]
}

// Confirm connects the server whose admin accepted, if the reply code is
// that server's: whoever intercepted the pairing code has another key.
func (s *Backups) Confirm(ctx context.Context, p Principal, id int64, reply string) (store.BackupLinkRow, error) {
	if err := s.ownerOf(ctx, p, id); err != nil {
		return store.BackupLinkRow{}, err
	}
	now := s.now()
	var peer []byte
	err := s.change(ctx, id, func(l *store.BackupLink) error {
		if l.Status != store.LinkOffered {
			return ErrConflict
		}
		if !federation.MatchFingerprint(l.ServerKey, reply) {
			return invalid("reply_code", "this is not the reply code of the server that used the pairing code")
		}
		l.Status, l.ConnectedAt, l.SecretHash, l.SecretExpires, peer = store.LinkConnected, &now, nil, nil, l.ServerKey
		return nil
	})
	if err != nil {
		return store.BackupLinkRow{}, err
	}
	s.greetSoon(ctx, peer)
	return s.db.BackupLinkRow(ctx, id)
}

// Disconnect ends a link from either side: the community's owner or the
// admin of the server.
func (s *Backups) Disconnect(ctx context.Context, p Principal, id int64) error {
	if !p.IsAdmin {
		if err := s.ownerOf(ctx, p, id); err != nil {
			return err
		}
	}
	now := s.now()
	var peer []byte
	err := s.change(ctx, id, func(l *store.BackupLink) error {
		if l.Status == store.LinkDisconnected {
			return nil
		}
		if l.Status == store.LinkLeading || l.Status == store.LinkMoved {
			return ErrConflict // people still need what it holds
		}
		l.Status, l.DisconnectedAt, l.SecretHash, l.SecretExpires, peer = store.LinkDisconnected, &now, nil, nil, l.ServerKey
		return nil
	})
	if err != nil {
		return err
	}
	s.greetSoon(ctx, peer)
	return nil
}

func (s *Backups) change(ctx context.Context, id int64, fn func(*store.BackupLink) error) error {
	return unwrapNotFound(s.db.InTx(ctx, func(tx *store.DB) error {
		l, err := tx.BackupLink(ctx, id, true)
		if err != nil {
			return err
		}
		if err := fn(&l); err != nil {
			return err
		}
		return tx.SaveBackupLink(ctx, l)
	}))
}

func unwrapNotFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// ownerOf: only the community's owner. Everybody else learns no more than
// they can see anyway.
func (s *Backups) ownerOf(ctx context.Context, p Principal, id int64) error {
	l, err := s.db.BackupLink(ctx, id, false)
	if err != nil {
		return unwrapNotFound(err)
	}
	if l.CommunityID == nil {
		return ErrNotFound
	}
	a, _, err := visible(ctx, s.db, *l.CommunityID, p)
	if err != nil {
		return err
	}
	if !a.owner() {
		return ErrForbidden
	}
	return nil
}

// hidden is the refusal for a caller who is not an admin.
func (s *Backups) hidden(ctx context.Context, p Principal, id int64) error {
	if err := s.ownerOf(ctx, p, id); err != nil {
		return err
	}
	return ErrForbidden
}
