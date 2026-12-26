package portable

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/jackc/pgx/v5"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
)

// A backup receives a community as separate items (FEDERATION §4), so that one
// person's data can be opened without the others':
//
//	index          settings, member list, journal; readable
//	person:<uid>   a member's profile, listings, deals, reviews; locked
//	avatar:<uid>, photo:<uid>, chat:<uid>   locked
//
// The index does not say whose the photos and chats are; the person's item does.
const (
	IndexItem = "index"

	itemMagic  = "gorage-item-v1\n"
	ageMagic   = "age-encryption.org/v1\n"
	itemHeader = len(itemMagic) + ed25519.SignatureSize + 8
	// MaxItem bounds one item's content.
	MaxItem = 20 << 20
)

var itemName = regexp.MustCompile(`^(index|(person|avatar|photo|chat):[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$`)

// ValidItem is the backup's check of what it is given: a known name, and
// nothing readable but the index.
func ValidItem(name string, data []byte) error {
	switch {
	case !itemName.MatchString(name):
		return errors.New("unknown item name")
	case name != IndexItem && !bytes.HasPrefix(data, []byte(ageMagic)):
		return errors.New("the item is not locked")
	}
	return nil
}

// Index is all a backup can read without anybody's consent.
type Index struct {
	Format    int            `json:"format"`
	Community Community      `json:"community"`
	People    []Identity     `json:"people"`
	Members   []Member       `json:"members"`
	Journal   []JournalEntry `json:"journal"`
	Rescuers  []Rescuer      `json:"rescuers"`
	Term      int64          `json:"term"` // how many times the main server has changed
}

// Rescuer may switch the main server and holds a rescue key.
type Rescuer struct {
	User       string     `json:"user" db:"user"`
	Recipient  *string    `json:"recipient" db:"recipient"`
	KeyAddedAt *time.Time `json:"key_added_at" db:"key_added_at"`
}

// Identity is how the backup recognises somebody who signs in.
type Identity struct {
	UID  string `json:"uid"`
	TgID *int64 `json:"tg_id"`
}

// Person is what one member gets back.
type Person struct {
	User     User      `json:"user"`
	Listings []Listing `json:"listings"`
	Photos   []Photo   `json:"photos"`
	Waitlist []Waiting `json:"waitlist"`
	Deals    []Deal    `json:"deals"` // on either side
	// Listings of others behind these deals, without the description.
	Bought  []Listing `json:"bought"`
	Reviews []Review  `json:"reviews"` // of these deals
	Reports []Report  `json:"reports"` // made by them
	Chats   []string  `json:"chats"`
}

type Chat struct {
	Conversation Conversation `json:"conversation"`
	Messages     []Message    `json:"messages"`
}

// Item is one piece of a copy. Digest changes when the content does and must
// stay on this server.
type Item struct {
	Name   string
	Digest []byte
	Load   func(context.Context) ([]byte, error)
}

// Items splits the community as it is now. Files are read only by Load, which
// returns media.ErrNotFound for one deleted since.
func Items(ctx context.Context, db *store.DB, blobs *media.Store, communityID int64) ([]Item, error) {
	doc, files, err := read(ctx, db, communityID)
	if err != nil {
		return nil, err
	}
	var out []Item
	add := func(name string, v any) error {
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("encode %s: %w", name, err)
		}
		sum := sha256.Sum256(data)
		out = append(out, Item{Name: name, Digest: sum[:], Load: func(context.Context) ([]byte, error) { return data, nil }})
		return nil
	}

	people, order := split(doc)
	index := Index{Format: Format, Community: doc.Community, Members: doc.Members, Journal: doc.Journal}
	for _, uid := range order {
		index.People = append(index.People, Identity{UID: uid, TgID: people[uid].User.TgID})
	}
	if index.Rescuers, index.Term, err = readRescuers(ctx, db, communityID); err != nil {
		return nil, err
	}
	if err := add(IndexItem, index); err != nil {
		return nil, err
	}
	for _, uid := range order {
		if err := add("person:"+uid, people[uid]); err != nil {
			return nil, err
		}
	}
	messages := map[string][]Message{}
	for _, m := range doc.Messages {
		messages[m.Conversation] = append(messages[m.Conversation], m)
	}
	for _, c := range doc.Conversations {
		if err := add("chat:"+c.UID, Chat{Conversation: c, Messages: messages[c.UID]}); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		parts := strings.Split(strings.TrimSuffix(f.name, ".jpg"), "/")
		name := ""
		switch {
		case parts[0] == "avatars":
			name = "avatar:" + parts[1]
		case parts[2] == "full": // the thumbnail can be made from it
			name = "photo:" + parts[1]
		default:
			continue
		}
		// A file never changes under its key.
		sum := sha256.Sum256([]byte(f.key))
		out = append(out, Item{Name: name, Digest: sum[:], Load: func(ctx context.Context) ([]byte, error) { return readBlob(ctx, blobs, f.key) }})
	}
	return out, nil
}

func readRescuers(ctx context.Context, db *store.DB, communityID int64) (out []Rescuer, term int64, err error) {
	err = pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT term FROM communities WHERE id = $1`, communityID).Scan(&term); err != nil {
			return fmt.Errorf("read term: %w", err)
		}
		out, err = rows[Rescuer](ctx, tx, `SELECT u.uid::text AS "user", r.recipient, r.key_added_at FROM rescuers r JOIN users u ON u.id = r.user_id WHERE r.community_id = $1 ORDER BY 1`, communityID)
		return err
	})
	return out, term, err
}

// split sorts the document by person; outsiders get nothing.
func split(doc Document) (people map[string]*Person, order []string) {
	people = map[string]*Person{}
	for _, u := range doc.Users {
		if u.TgID == nil && u.DisplayName == AnonymousName {
			continue
		}
		people[u.UID] = &Person{User: u}
		order = append(order, u.UID)
	}
	each := func(fn func(*Person), uids ...string) {
		for i, uid := range uids {
			if p := people[uid]; p != nil && (i == 0 || uid != uids[0]) {
				fn(p)
			}
		}
	}
	listings := map[string]Listing{}
	for _, l := range doc.Listings {
		listings[l.UID] = l
		each(func(p *Person) { p.Listings = append(p.Listings, l) }, l.Seller)
	}
	for _, ph := range doc.Photos {
		each(func(p *Person) { p.Photos = append(p.Photos, ph) }, listings[ph.Listing].Seller)
	}
	for _, w := range doc.Waitlist {
		each(func(p *Person) { p.Waitlist = append(p.Waitlist, w) }, listings[w.Listing].Seller)
	}
	deals := map[string]Deal{}
	for _, d := range doc.Deals {
		deals[d.UID] = d
		l := listings[d.Listing]
		each(func(p *Person) { p.Deals = append(p.Deals, d) }, l.Seller, d.Buyer)
		if d.Buyer != l.Seller {
			l.Description = ""
			each(func(p *Person) { p.Bought = append(p.Bought, l) }, d.Buyer)
		}
	}
	for _, r := range doc.Reviews {
		d := deals[r.Deal]
		each(func(p *Person) { p.Reviews = append(p.Reviews, r) }, listings[d.Listing].Seller, d.Buyer)
	}
	for _, r := range doc.Reports {
		each(func(p *Person) { p.Reports = append(p.Reports, r) }, r.Reporter)
	}
	for _, c := range doc.Conversations {
		each(func(p *Person) { p.Chats = append(p.Chats, c.UID) }, listings[c.Listing].Seller, c.Buyer)
	}
	return people, order
}

func itemDigest(community, name string, at uint64, data []byte) []byte {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s%s\n%s\n%d\n", itemMagic, community, name, at) // a hash never fails
	h.Write(data)
	return h.Sum(nil)
}

// Seal locks an item. Anybody can encrypt to a public key, so the main server
// also signs it, inside: a backup can neither make up an item nor pass one
// person's off as another's.
func Seal(community, name string, data []byte, server ed25519.PrivateKey, to []age.Recipient, now time.Time) ([]byte, error) {
	at := uint64(now.Unix()) //nolint:gosec // after 1970
	var buf bytes.Buffer
	enc, err := age.Encrypt(&buf, to...)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	head := append([]byte(itemMagic), ed25519.Sign(server, itemDigest(community, name, at, data))...)
	head = binary.BigEndian.AppendUint64(head, at)
	for _, b := range [][]byte{head, data} {
		if _, err := enc.Write(b); err != nil {
			return nil, fmt.Errorf("lock %s: %w", name, err)
		}
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// OpenItem decrypts a locked item. The result still carries the main server's
// signature, so that it can be passed on and checked again.
func OpenItem(name string, locked []byte, keys ...age.Identity) ([]byte, error) {
	dec, err := age.Decrypt(bytes.NewReader(locked), keys...)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	opened, err := io.ReadAll(io.LimitReader(dec, int64(itemHeader+MaxItem)+1))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	return opened, nil
}

// CheckOpened checks that the main server made this item of this community,
// and returns its content and when it was sealed.
func CheckOpened(community, name string, opened []byte, server ed25519.PublicKey) ([]byte, time.Time, error) {
	if len(opened) < itemHeader || len(opened) > itemHeader+MaxItem || !bytes.HasPrefix(opened, []byte(itemMagic)) {
		return nil, time.Time{}, fmt.Errorf("open %s: %w", name, ErrBadFile)
	}
	sig, rest := opened[len(itemMagic):len(itemMagic)+ed25519.SignatureSize], opened[len(itemMagic)+ed25519.SignatureSize:]
	at, data := binary.BigEndian.Uint64(rest), rest[8:]
	if !ed25519.Verify(server, itemDigest(community, name, at, data), sig) {
		return nil, time.Time{}, fmt.Errorf("open %s: not signed by the main server", name)
	}
	return data, time.Unix(int64(at), 0).UTC(), nil //nolint:gosec // signed by the server
}
