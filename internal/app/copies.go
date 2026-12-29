package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"filippo.io/age"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/store"
)

const (
	// keepReplaced is how long a backup can go back to an earlier copy.
	keepReplaced = 7 * 24 * time.Hour
	// copyBatch is about how much one request carries.
	copyBatch = 4 << 20
	// readableEvery: people whose data the backup may read are to lose
	// minutes, not an hour. A little less than the job's own interval.
	readableEvery = 4 * time.Minute

	problemNoKeys      = "no_keys"
	problemUnreachable = "unreachable"
	problemFull        = "full"
	problemFailed      = "failed"
)

type copyRequest struct {
	Community string     `json:"community"`
	Items     []copyItem `json:"items,omitempty"`
	// All names of a complete copy, after its items: whatever else the backup
	// has is out of date.
	Complete []string `json:"complete,omitempty"`
}

type copyItem struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

type copyResponse struct {
	Missing []string `json:"missing,omitempty"`
}

// CopyAll renews the backups that are due; a job.
func (s *Backups) CopyAll(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	links, err := s.db.DueCopies(ctx, s.now().Add(-s.cfg.CopyEvery), s.now().Add(-readableEvery))
	if err != nil {
		return err
	}
	var errs []error
	for _, l := range links {
		err := s.db.WithCopyLock(ctx, l.ID, func() error {
			problem, err := s.copy(ctx, l)
			if problem == "" {
				return err
			}
			// Expected at times, shown to the owner, and tried again soon.
			s.logger.WarnContext(ctx, "backup not renewed", "link", l.ID, "problem", problem, "error", err)
			return s.db.CopyFailed(ctx, l.ID, problem)
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("copy link %d: %w", l.ID, err))
		}
	}
	return errors.Join(errs...)
}

// copy sends what has changed since the last time, then the list of
// everything. It returns a problem the owner can see, with its cause.
func (s *Backups) copy(ctx context.Context, l store.BackupLink) (problem string, err error) {
	keys, err := s.db.RescueKeys(ctx, *l.CommunityID)
	if err != nil {
		return "", err
	}
	sent, err := s.db.SentItems(ctx, l.ID)
	if err != nil {
		return "", err
	}
	// Without a key nothing new can be locked, but what people deleted must
	// still disappear from an earlier copy.
	noKeys := len(keys) == 0
	if noKeys && len(sent) == 0 {
		return problemNoKeys, nil
	}
	lock := sha256.New()
	var to []age.Recipient
	for _, k := range keys {
		r, err := age.ParseHybridRecipient(k)
		if err != nil {
			return problemFailed, errors.New("a stored rescue key is not valid")
		}
		to = append(to, r)
		lock.Write([]byte(k + "\n"))
	}
	keysHash := lock.Sum(nil)

	// First hear whether it is there, and still wants to be the backup.
	srv, err := s.db.ServerByKey(ctx, l.ServerKey)
	if err != nil {
		return "", err
	}
	if err := s.greet(ctx, srv); err != nil {
		return problemUnreachable, err
	}
	if srv, err = s.db.ServerByKey(ctx, l.ServerKey); err != nil {
		return "", err
	}
	if l, err = s.db.BackupLink(ctx, l.ID, false); err != nil || l.Status != store.LinkConnected {
		return "", err
	}
	self, _, err := s.Self(ctx)
	if err != nil {
		return "", err
	}

	started := s.now()
	allowed, err := s.db.AllowedPeople(ctx, l.ID)
	if err != nil {
		return "", err
	}
	items, err := portable.Items(ctx, s.db, s.blobs, *l.CommunityID, portable.Consent{Allowed: allowed, Secret: self.Seed()})
	if err != nil {
		return "", err
	}
	out := &copySender{s: s, link: l, server: srv, key: self}
	var names []string
	for _, it := range items {
		how := keysHash
		if it.Readable {
			how = []byte("readable") // a changed answer means sending it again
		}
		sum := sha256.Sum256(append(bytes.Clone(it.Digest), how...))
		if bytes.Equal(sent[it.Name], sum[:]) {
			names = append(names, it.Name)
			continue
		}
		if noKeys && !it.Readable {
			if sent[it.Name] != nil {
				names = append(names, it.Name) // the earlier version stays
			}
			continue
		}
		data, err := it.Load(ctx)
		if errors.Is(err, media.ErrNotFound) {
			continue // deleted since, or lost earlier
		}
		if err != nil {
			return "", err
		}
		if len(data) > portable.MaxItem {
			return problemFailed, fmt.Errorf("item %s is too large: %d bytes", it.Name, len(data))
		}
		switch {
		case it.Name == portable.IndexItem:
		case it.Readable:
			data = portable.Sign(l.CommunityUID, it.Name, data, self, started)
		default:
			if data, err = portable.Seal(l.CommunityUID, it.Name, data, self, to, started); err != nil {
				return "", err
			}
		}
		if err := out.add(ctx, it.Name, data, sum[:]); err != nil {
			return copyProblem(err)
		}
		names = append(names, it.Name)
	}
	if err := out.flush(ctx); err != nil {
		return copyProblem(err)
	}
	var resp copyResponse
	if err := s.client.Post(ctx, self, srv.URL, srv.Key, PathCopy, copyRequest{Community: l.CommunityUID, Complete: names}, &resp); err != nil {
		return copyProblem(err)
	}
	current := make(map[string]bool, len(names))
	for _, n := range names {
		current[n] = true
	}
	forget := resp.Missing // for example, the backup was restored from an old one itself
	for n := range sent {
		if !current[n] {
			forget = append(forget, n)
		}
	}
	if err := s.db.ForgetSentItems(ctx, l.ID, forget); err != nil {
		return "", err
	}
	if len(resp.Missing) > 0 {
		return problemFailed, fmt.Errorf("the backup lacks %d items; they will be sent again", len(resp.Missing))
	}
	if noKeys {
		return problemNoKeys, nil
	}
	s.logger.InfoContext(ctx, "backup renewed", "link", l.ID, "items", len(names), "sent", out.count)
	return "", s.db.CopyDone(ctx, l.ID, started)
}

func copyProblem(err error) (string, error) {
	var refusal *federation.Refusal
	switch {
	case errors.As(err, &refusal) && refusal.Status == http.StatusInsufficientStorage:
		return problemFull, err
	case errors.As(err, &refusal):
		return problemFailed, err
	case errors.Is(err, federation.ErrUnreachable):
		return problemUnreachable, err
	}
	return "", err
}

type copySender struct {
	s       *Backups
	link    store.BackupLink
	server  store.Server
	key     ed25519.PrivateKey
	batch   []copyItem
	digests [][]byte
	size    int
	count   int
}

func (o *copySender) add(ctx context.Context, name string, data, digest []byte) error {
	if o.size+len(data) > copyBatch {
		if err := o.flush(ctx); err != nil {
			return err
		}
	}
	o.batch, o.digests, o.size = append(o.batch, copyItem{name, data}), append(o.digests, digest), o.size+len(data)
	return nil
}

func (o *copySender) flush(ctx context.Context) error {
	if len(o.batch) == 0 {
		return nil
	}
	var resp copyResponse
	if err := o.s.client.Post(ctx, o.key, o.server.URL, o.server.Key, PathCopy, copyRequest{Community: o.link.CommunityUID, Items: o.batch}, &resp); err != nil {
		return err
	}
	names := make([]string, len(o.batch))
	for i, it := range o.batch {
		names[i] = it.Name
	}
	// At once: an interrupted copy goes on from here.
	if err := o.s.db.SaveSentItems(ctx, o.link.ID, names, o.digests); err != nil {
		return err
	}
	o.count += len(o.batch)
	o.batch, o.digests, o.size = nil, nil, 0
	return nil
}

// --- The backup server

// BodyLimit is how much this server reads from a sender.
func (s *Backups) BodyLimit(ctx context.Context, from ed25519.PublicKey, path string) int64 {
	if path == PathCopy {
		if links, err := s.db.LiveLinks(ctx, from, false); err == nil && len(links) > 0 {
			return federation.MaxCopy
		}
	}
	return federation.MaxBody
}

func (s *Backups) receiveCopy(ctx context.Context, from ed25519.PublicKey, in copyRequest) (copyResponse, error) {
	l, err := s.db.KeptLink(ctx, from, in.Community)
	if errors.Is(err, store.ErrNotFound) {
		return copyResponse{}, refuse(http.StatusForbidden)
	}
	if err != nil {
		return copyResponse{}, err
	}
	used, err := s.db.CopySize(ctx, l.ID)
	if err != nil {
		return copyResponse{}, err
	}
	for _, it := range in.Items {
		if err := portable.ValidItem(in.Community, it.Name, it.Data, from); err != nil {
			s.logger.WarnContext(ctx, "copy refused", "link", l.ID, "error", err)
			return copyResponse{}, refuse(http.StatusUnprocessableEntity)
		}
		if used += int64(len(it.Data)); used > s.cfg.MaxCopySize {
			return copyResponse{}, refuse(http.StatusInsufficientStorage)
		}
	}
	for _, it := range in.Items {
		if err := s.keep(ctx, l.ID, it); err != nil {
			return copyResponse{}, err
		}
	}
	if len(in.Complete) == 0 {
		return copyResponse{}, nil
	}
	missing, err := s.db.FinishCopy(ctx, l.ID, in.Complete, s.now())
	if err != nil || len(missing) > 0 {
		return copyResponse{Missing: missing}, err
	}
	return copyResponse{}, s.rememberPeople(ctx, l.ID)
}

func (s *Backups) keep(ctx context.Context, linkID int64, it copyItem) error {
	var rnd [16]byte
	_, _ = rand.Read(rnd[:]) // crypto/rand.Read never returns an error
	key := "backups/" + strconv.FormatInt(linkID, 10) + "/" + hex.EncodeToString(rnd[:])
	if err := s.blobs.Put(ctx, key, it.Data); err != nil {
		return err
	}
	drop, err := s.db.ReplaceItem(ctx, linkID, it.Name, key, int64(len(it.Data)), s.now())
	if err != nil {
		s.removeFiles(ctx, []string{key})
		return err
	}
	s.removeFiles(ctx, drop)
	return nil
}

// removeFiles deletes files nothing refers to any more; an orphan at worst.
func (s *Backups) removeFiles(ctx context.Context, keys []string) {
	for _, key := range keys {
		if err := s.blobs.Delete(context.WithoutCancel(ctx), key); err != nil {
			s.logger.WarnContext(ctx, "backup file not deleted", "key", key, "error", err)
		}
	}
}

// Cleanup removes what was replaced long ago; a job.
func (s *Backups) Cleanup(ctx context.Context) error {
	keys, err := s.db.DropReplacedItems(ctx, s.now().Add(-keepReplaced))
	s.removeFiles(ctx, keys)
	return errors.Join(err, s.db.DeleteExpiredRescueSessions(ctx, s.now()), s.db.ForgetSilentServers(ctx, s.now().Add(-silentAfter)))
}

// DeleteCopy frees the space of a backup that is over. Only then: while
// connected, people count on it.
func (s *Backups) DeleteCopy(ctx context.Context, p Principal, id int64) error {
	if !p.IsAdmin {
		return s.hidden(ctx, p, id)
	}
	l, err := s.db.BackupLink(ctx, id, false)
	if err != nil {
		return unwrapNotFound(err)
	}
	if l.Side != store.SideBackup {
		return ErrNotFound
	}
	if l.Status != store.LinkDisconnected {
		return ErrConflict
	}
	keys, err := s.db.DropCopy(ctx, id)
	s.removeFiles(ctx, keys)
	return err
}
