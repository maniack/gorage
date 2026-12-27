package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/store"
	tgauth "github.com/maniack/gorage/internal/telegram/auth"
)

// RescueTTL is how long the rescuer's program may work with one code.
const RescueTTL = time.Hour

// RecoverParam is the launch that asks a server to recover one's data.
func RecoverParam(community string, server []byte) string {
	return startParam("back", community, server, 0)
}

// --- The member

// RecoveryStatus is empty if nothing was asked.
func (s *Backups) RecoveryStatus(ctx context.Context, k KeptCommunity) (status, param string, err error) {
	key, _, err := s.Self(ctx)
	if err != nil {
		return "", "", err
	}
	param = RecoverParam(k.CommunityUID, publicKey(key))
	if k.Allowed && k.Status == store.LinkLeading {
		return store.RecoveryDone, param, nil // it was readable
	}
	r, err := s.db.Recovery(ctx, k.ID, k.PersonUID)
	if errors.Is(err, store.ErrNotFound) {
		return "", param, nil
	}
	return r.Status, param, err
}

// AskRecovery records a member's wish to have their data here.
func (s *Backups) AskRecovery(ctx context.Context, p Principal, linkID int64, initData string) error {
	l, person, err := s.leading(ctx, p, linkID)
	if err != nil {
		return err
	}
	key, _, err := s.Self(ctx)
	if err != nil {
		return err
	}
	if err := s.ownProof(p, initData, RecoverParam(l.CommunityUID, publicKey(key))); err != nil {
		return err
	}
	return s.db.SaveRecovery(ctx, store.RecoveryRequest{LinkID: linkID, PersonUID: person.PersonUID, UserID: p.User.ID, BotID: s.cfg.BotID, InitData: withoutHash(initData), CreatedAt: s.now()})
}

// leading loads a link through which this server leads a community the caller
// is in.
func (s *Backups) leading(ctx context.Context, p Principal, linkID int64) (store.BackupLink, store.KeptPerson, error) {
	person, err := s.db.KeptPerson(ctx, linkID, p.User.TgID)
	if err != nil {
		return store.BackupLink{}, person, unwrapNotFound(err)
	}
	if person.Status != store.StatusActive {
		return store.BackupLink{}, person, ErrNotFound
	}
	l, err := s.db.BackupLink(ctx, linkID, false)
	if err != nil {
		return l, person, unwrapNotFound(err)
	}
	if l.Status != store.LinkLeading {
		return l, person, ErrConflict
	}
	return l, person, nil
}

// --- The owner or a rescuer, on the page

func (s *Backups) rescuerOf(ctx context.Context, p Principal, linkID int64) (store.BackupLink, error) {
	l, _, err := s.leading(ctx, p, linkID)
	if err != nil {
		return l, err
	}
	role, err := s.db.RescueRole(ctx, *l.CommunityID, p.User.TgID)
	if err != nil {
		return l, err
	}
	if role == "" {
		return l, ErrForbidden
	}
	return l, nil
}

func (s *Backups) Recoveries(ctx context.Context, p Principal, linkID int64) ([]store.RecoveryRow, error) {
	if _, err := s.rescuerOf(ctx, p, linkID); err != nil {
		return nil, err
	}
	return s.db.Recoveries(ctx, linkID)
}

const rescuePrefix = "gorage-rescue1."

// RescueCode tells the rescuer's program where to work and lets it in.
type RescueCode struct {
	URL   string `json:"u"`
	Token []byte `json:"t"`
}

func (c RescueCode) String() string {
	data, _ := json.Marshal(c) //nolint:errchkjson // plain values only
	return rescuePrefix + base64.RawURLEncoding.EncodeToString(data)
}

func ParseRescueCode(s string) (RescueCode, error) {
	var c RescueCode
	raw, ok := strings.CutPrefix(strings.TrimSpace(s), rescuePrefix)
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if !ok || err != nil || json.Unmarshal(data, &c) != nil || len(c.Token) == 0 || federation.ValidOrigin(c.URL) != nil {
		return RescueCode{}, errors.New("this is not a rescue code")
	}
	return c, nil
}

func (s *Backups) NewRescueCode(ctx context.Context, p Principal, linkID int64) (string, time.Time, error) {
	if _, err := s.rescuerOf(ctx, p, linkID); err != nil {
		return "", time.Time{}, err
	}
	token := make([]byte, 32)
	_, _ = rand.Read(token) // crypto/rand.Read never returns an error
	expires := s.now().Add(RescueTTL)
	if err := s.db.CreateRescueSession(ctx, store.RescueSession{TokenHash: secretHash(token), LinkID: linkID, UserID: p.User.ID, ExpiresAt: expires}); err != nil {
		return "", time.Time{}, err
	}
	return RescueCode{URL: s.cfg.URL, Token: token}.String(), expires, nil
}

// --- The rescuer's program

// Rescue is one run of the program.
type Rescue struct {
	s    *Backups
	link store.BackupLink
}

// OpenRescue checks the program's token, and that its owner may still use it.
func (s *Backups) OpenRescue(ctx context.Context, token string) (*Rescue, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) == 0 {
		return nil, ErrUnauthorized
	}
	session, err := s.db.RescueSession(ctx, secretHash(raw), s.now())
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	u, err := s.db.UserByID(ctx, session.UserID)
	if err != nil {
		return nil, err
	}
	if u.BannedAt != nil {
		return nil, ErrUnauthorized
	}
	l, err := s.rescuerOf(ctx, Principal{User: u}, session.LinkID)
	if err != nil {
		return nil, err
	}
	return &Rescue{s: s, link: l}, nil
}

// RescueJob is what the program is given. It trusts none of it: names,
// requests and items are checked against the main server's signatures and
// Telegram's.
type RescueJob struct {
	Community string                `json:"community"`
	Title     string                `json:"title"`
	Server    federation.SignedCard `json:"server"` // this one
	Main      federation.SignedCard `json:"main"`   // the one that made the items
	Requests  []RescueRequest       `json:"requests"`
	// People who had allowed this server: their chats with those who ask now
	// can be opened too. The program checks it by their signed items.
	Allowed []string `json:"allowed"`
}

type RescueRequest struct {
	Person   string `json:"person"`
	BotID    int64  `json:"bot_id"`
	InitData string `json:"init_data"`
	Status   string `json:"status"`
}

func (r *Rescue) Job(ctx context.Context) (RescueJob, error) {
	_, self, err := r.s.Self(ctx)
	if err != nil {
		return RescueJob{}, err
	}
	srv, err := r.s.db.ServerByKey(ctx, r.link.ServerKey)
	if err != nil {
		return RescueJob{}, err
	}
	job := RescueJob{Community: r.link.CommunityUID, Title: r.link.CommunityTitle, Server: self, Requests: []RescueRequest{}}
	if err := json.Unmarshal(srv.Card, &job.Main); err != nil {
		return RescueJob{}, fmt.Errorf("main server's card: %w", err)
	}
	rows, err := r.s.db.Recoveries(ctx, r.link.ID)
	if err != nil {
		return RescueJob{}, err
	}
	for _, x := range rows {
		if x.Status != store.RecoveryRefused {
			job.Requests = append(job.Requests, RescueRequest{Person: x.PersonUID, BotID: x.BotID, InitData: x.InitData, Status: x.Status})
		}
	}
	job.Allowed, err = r.s.db.KeptAllowed(ctx, r.link.ID)
	return job, err
}

// Item is an item as received.
func (r *Rescue) Item(ctx context.Context, name string) ([]byte, error) {
	if name == portable.IndexItem {
		return nil, ErrNotFound
	}
	data, err := r.s.readItem(ctx, r.link.ID, name)
	if errors.Is(err, media.ErrNotFound) {
		return nil, ErrNotFound
	}
	return data, unwrapNotFound(err)
}

// Decide closes a request.
func (r *Rescue) Decide(ctx context.Context, person, status string) error {
	if status != store.RecoveryDone && status != store.RecoveryRefused {
		return invalid("status", "done or refused")
	}
	req, err := r.s.db.Recovery(ctx, r.link.ID, person)
	if err != nil {
		return unwrapNotFound(err)
	}
	if req.Status == store.RecoveryDone {
		return nil
	}
	return r.s.db.DecideRecovery(ctx, r.link.ID, person, status, r.s.now())
}

// Put takes an opened item with the main server's signature still on it, and
// adds it to the community. The person comes first, then what belongs to
// them; chats need both sides to have asked.
func (r *Rescue) Put(ctx context.Context, name string, opened []byte) error {
	data, _, err := portable.CheckOpened(r.link.CommunityUID, name, opened, ed25519.PublicKey(r.link.ServerKey))
	if err != nil {
		return invalid("item", err.Error())
	}
	index, err := r.s.readItem(ctx, r.link.ID, portable.IndexItem)
	if err != nil {
		return err
	}
	ix, err := portable.ParseIndex(index)
	if err != nil {
		return err
	}
	merge := portable.NewMerger(r.s.db, *r.link.CommunityID, ix)
	kind, uid, _ := strings.Cut(name, ":")
	switch kind {
	case "person":
		var p portable.Person
		if err := json.Unmarshal(data, &p); err != nil || p.User.UID != uid {
			return invalid("item", "malformed")
		}
		if _, err := r.asked(ctx, uid); err != nil {
			return err
		}
		if err := merge.Person(ctx, p); err != nil {
			return err
		}
		return r.s.db.KeepOpenedPerson(ctx, r.link.ID, uid, data)
	case "avatar":
		if _, err := r.asked(ctx, uid); err != nil {
			return err
		}
		return r.s.addPicture(ctx, data, false, func(key string) (bool, error) { return merge.Avatar(ctx, uid, key+".jpg") })
	case "photo":
		ph, err := r.openedPhoto(ctx, uid)
		if err != nil {
			return err
		}
		return r.s.addPicture(ctx, data, true, func(key string) (bool, error) { return merge.Photo(ctx, ph, key) })
	case "chat":
		var c portable.Chat
		if err := json.Unmarshal(data, &c); err != nil || c.Conversation.UID != uid {
			return invalid("item", "malformed")
		}
		seller, err := r.s.db.ListingSellerPerson(ctx, r.link.ID, c.Conversation.Listing)
		if err != nil {
			return unwrapNotFound(err)
		}
		for _, person := range []string{seller, c.Conversation.Buyer} {
			if slices.Contains(ix.Allowed, person) {
				continue
			}
			if _, err := r.asked(ctx, person); err != nil {
				return err
			}
		}
		return merge.Chat(ctx, c)
	}
	return ErrNotFound
}

// asked: nothing is taken for somebody who did not ask.
func (r *Rescue) asked(ctx context.Context, person string) (store.RecoveryRequest, error) {
	req, err := r.s.db.Recovery(ctx, r.link.ID, person)
	if errors.Is(err, store.ErrNotFound) || (err == nil && req.Status == store.RecoveryRefused) {
		return req, ErrForbidden
	}
	return req, err
}

// openedPhoto finds a photo in the persons being recovered.
func (r *Rescue) openedPhoto(ctx context.Context, uid string) (portable.Photo, error) {
	rows, err := r.s.db.Recoveries(ctx, r.link.ID)
	if err != nil {
		return portable.Photo{}, err
	}
	for _, x := range rows {
		if x.Person == nil || x.Status == store.RecoveryRefused {
			continue
		}
		var p portable.Person
		if err := json.Unmarshal(x.Person, &p); err != nil {
			return portable.Photo{}, fmt.Errorf("opened person: %w", err)
		}
		if i := slices.IndexFunc(p.Photos, func(ph portable.Photo) bool { return ph.UID == uid }); i >= 0 {
			return p.Photos[i], nil
		}
	}
	return portable.Photo{}, ErrForbidden
}

// addPicture stores the files under a new key and removes them again if they
// turn out not to be needed.
func (s *Backups) addPicture(ctx context.Context, data []byte, thumb bool, add func(key string) (bool, error)) error {
	pic, err := media.Process(bytes.NewReader(data))
	if err != nil {
		return invalid("item", "not a picture")
	}
	var rnd [12]byte
	_, _ = rand.Read(rnd[:]) // crypto/rand.Read never returns an error
	key := "avatars/restored/" + hex.EncodeToString(rnd[:])
	files := map[string][]byte{key + ".jpg": data}
	if thumb {
		key = "photos/restored/" + hex.EncodeToString(rnd[:])
		files = map[string][]byte{blobPath(key, "full"): data, blobPath(key, "thumb"): pic.Thumb}
	}
	used := false
	defer func() {
		if !used {
			for name := range files {
				s.removeFiles(ctx, []string{name})
			}
		}
	}()
	for name, b := range files {
		if err := s.blobs.Put(ctx, name, b); err != nil {
			return err
		}
	}
	used, err = add(key)
	return err
}

// --- What the program checks on the rescuer's own computer

// CheckRequest makes sure that Telegram confirms the request, that it is
// about this community on this server, and returns who made it.
func CheckRequest(job RescueJob, server ed25519.PublicKey, req RescueRequest, telegram ed25519.PublicKey) (tgID int64, at time.Time, err error) {
	proof, err := tgauth.VerifyProof(req.InitData, req.BotID, telegram)
	if err != nil {
		return 0, time.Time{}, err
	}
	if proof.StartParam != RecoverParam(job.Community, server) {
		return 0, time.Time{}, errors.New("the launch was for something else")
	}
	return proof.UserID, proof.At, nil
}
