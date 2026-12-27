// Package rescue is the owner's or a rescuer's side of recovering members'
// data (FEDERATION §5). It runs on that person's own computer: the secret key
// never leaves it, and nothing the new server says is taken on trust.
package rescue

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/store"
	tgauth "github.com/maniack/gorage/internal/telegram/auth"
)

// Options of one run.
type Options struct {
	Code    app.RescueCode
	Keys    []age.Identity
	Trusted []string // codes of servers whose copies the rescuer trusts
	In      io.Reader
	Out     io.Writer
	// Telegram's key, except in tests.
	Telegram ed25519.PublicKey
}

// Run goes through the requests, asking about each.
func Run(ctx context.Context, o Options) error {
	client, err := newClient(o.Code)
	if err != nil {
		return err
	}
	if o.Telegram == nil {
		o.Telegram = tgauth.TelegramKey
	}
	r := &rescuer{client: client, keys: o.Keys, trusted: o.Trusted, telegram: o.Telegram, in: bufio.NewReader(o.In), out: o.Out}
	return r.run(ctx)
}

type rescuer struct {
	client   *client
	keys     []age.Identity
	trusted  []string
	telegram ed25519.PublicKey
	in       *bufio.Reader
	out      io.Writer

	job    app.RescueJob
	main   ed25519.PublicKey
	server federation.Card
}

func (r *rescuer) say(format string, args ...any) error {
	_, err := fmt.Fprintf(r.out, format+"\n", args...)
	return err
}

func (r *rescuer) ask(question string) (bool, error) {
	if _, err := fmt.Fprintf(r.out, "%s [y/N] ", question); err != nil {
		return false, err
	}
	line, err := r.in.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return false, errors.New("no answer")
	}
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes", nil
}

type openedPerson struct {
	request app.RescueRequest
	raw     []byte // with the signature
	data    portable.Person
	at      time.Time
}

func (r *rescuer) run(ctx context.Context) error {
	if err := r.client.do(ctx, http.MethodGet, "/rescue", nil, &r.job); err != nil {
		return err
	}
	if err := r.checkServers(); err != nil {
		return err
	}
	opened := map[string]*openedPerson{}
	waiting := 0
	for _, req := range r.job.Requests {
		p, err := r.open(ctx, req)
		if err != nil {
			// Somebody else's request may still be fine.
			if err := r.say("Skipped a request that does not check out: %v", err); err != nil {
				return err
			}
			continue
		}
		if req.Status == store.RecoveryRequested {
			waiting++
			ok, err := r.approve(ctx, p)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		opened[req.Person] = p
	}
	if waiting == 0 {
		return r.say("Nobody is waiting.")
	}
	for _, uid := range r.job.Allowed {
		if opened[uid] != nil {
			continue
		}
		p, err := r.allowed(ctx, uid)
		if errors.Is(err, media.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		opened[uid] = p
	}
	chats, err := r.chats(ctx, opened)
	if err != nil {
		return err
	}
	for _, p := range opened {
		if p.request.Status == store.RecoveryRequested {
			if err := r.client.do(ctx, http.MethodPost, "/rescue/people/"+p.request.Person, map[string]string{"status": store.RecoveryDone}, nil); err != nil {
				return err
			}
		}
	}
	return r.say("Done. Chats opened: %d. A chat opens once both people have asked.", chats)
}

// allowed loads somebody who had let this server read their data. That the
// main server signed the item readable is the proof; the backup's word is not.
func (r *rescuer) allowed(ctx context.Context, uid string) (*openedPerson, error) {
	var data []byte
	if err := r.client.do(ctx, http.MethodGet, "/rescue/items/"+url.PathEscape("person:"+uid), nil, &data); err != nil {
		return nil, err
	}
	if !portable.Readable(data) {
		return nil, errors.New("the server says that somebody allowed it, but their data is locked; nothing more was opened")
	}
	data, _, err := portable.CheckOpened(r.job.Community, "person:"+uid, data, r.main)
	if err != nil {
		return nil, err
	}
	p := &openedPerson{request: app.RescueRequest{Person: uid, Status: store.RecoveryDone}}
	if err := json.Unmarshal(data, &p.data); err != nil {
		return nil, fmt.Errorf("a person's data: %w", err)
	}
	return p, nil
}

// checkServers: a dishonest backup could present items of its own making, so
// the main server's key must be one the rescuer knows from before.
func (r *rescuer) checkServers() error {
	var err error
	if r.server, err = r.job.Server.Open(); err != nil {
		return fmt.Errorf("the server's card: %w", err)
	}
	main, err := r.job.Main.Open()
	if err != nil {
		return fmt.Errorf("the main server's card: %w", err)
	}
	r.main = main.Key
	if err := r.say("Community: %s\nThe data goes to: %s (%s)\nThe copies were made by: %s (%s)", Printable(r.job.Title), Printable(r.server.Name), r.server.URL, Printable(main.Name), main.URL); err != nil {
		return err
	}
	if slices.ContainsFunc(r.trusted, func(code string) bool { return federation.MatchFingerprint(main.Key, code) }) {
		return nil
	}
	if len(r.trusted) > 0 {
		return fmt.Errorf("the copies were made by an unknown server, code %s; your key file names another. If you know it to be right, repeat with --server", federation.Fingerprint(main.Key))
	}
	ok, err := r.ask(fmt.Sprintf("Your key file does not name the main server. Is its code %s?", federation.Fingerprint(main.Key)))
	if err == nil && !ok {
		err = errors.New("stopped: nothing was opened")
	}
	return err
}

// open decrypts a person's item and checks that it was that very person who
// asked.
func (r *rescuer) open(ctx context.Context, req app.RescueRequest) (*openedPerson, error) {
	tgID, at, err := app.CheckRequest(r.job, r.server.Key, req, r.telegram)
	if err != nil {
		return nil, err
	}
	p := &openedPerson{request: req, at: at}
	var data []byte
	if p.raw, data, err = r.item(ctx, "person:"+req.Person); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &p.data); err != nil {
		return nil, fmt.Errorf("a person's data: %w", err)
	}
	if p.data.User.UID != req.Person || p.data.User.TgID == nil || *p.data.User.TgID != tgID {
		return nil, errors.New("the request came from somebody else")
	}
	return p, nil
}

func (r *rescuer) item(ctx context.Context, name string) (raw, data []byte, err error) {
	var locked []byte
	if err := r.client.do(ctx, http.MethodGet, "/rescue/items/"+url.PathEscape(name), nil, &locked); err != nil {
		return nil, nil, err
	}
	if raw = locked; !portable.Readable(locked) {
		if raw, err = portable.OpenItem(name, locked, r.keys...); err != nil {
			return nil, nil, err
		}
	}
	data, _, err = portable.CheckOpened(r.job.Community, name, raw, r.main)
	return raw, data, err
}

func (r *rescuer) approve(ctx context.Context, p *openedPerson) (bool, error) {
	who := Printable(p.data.User.DisplayName)
	if u := p.data.User.TgUsername; u != nil {
		who += " (@" + Printable(*u) + ")"
	}
	if err := r.say("\n%s asked for their data on %s.\nAfterwards the admin of %s will be able to read it: %d listings, %d photos, %d deals, and chats with others who asked.\nA link can be opened by mistake. Write to them first and make sure that they really asked.",
		who, p.at.Local().Format("2 Jan 2006 15:04"), Printable(r.server.Name), len(p.data.Listings), len(p.data.Photos), len(p.data.Deals)); err != nil {
		return false, err
	}
	ok, err := r.ask("Open?")
	if err != nil {
		return false, err
	}
	if !ok {
		refuse, err := r.ask("Refuse the request for good? Otherwise it stays for the next time.")
		if err != nil || !refuse {
			return false, err
		}
		return false, r.client.do(ctx, http.MethodPost, "/rescue/people/"+p.request.Person, map[string]string{"status": store.RecoveryRefused}, nil)
	}
	if err := r.send(ctx, "person:"+p.request.Person, p.raw); err != nil {
		return false, err
	}
	var pictures []string
	if p.data.User.Avatar {
		pictures = append(pictures, "avatar:"+p.request.Person)
	}
	for _, ph := range p.data.Photos {
		pictures = append(pictures, "photo:"+ph.UID)
	}
	missing := 0
	for _, name := range pictures {
		raw, _, err := r.item(ctx, name)
		if errors.Is(err, media.ErrNotFound) {
			missing++
			continue
		}
		if err != nil {
			return false, err
		}
		if err := r.send(ctx, name, raw); err != nil {
			return false, err
		}
	}
	if missing > 0 {
		if err := r.say("Photos that are not in the copy: %d", missing); err != nil {
			return false, err
		}
	}
	return true, r.say("Opened: %s", who)
}

// chats opens those both of whose sides have asked.
func (r *rescuer) chats(ctx context.Context, people map[string]*openedPerson) (int, error) {
	sides, fresh := map[string]int{}, map[string]bool{}
	for _, p := range people {
		for _, uid := range p.data.Chats {
			sides[uid]++
			fresh[uid] = fresh[uid] || p.request.Status == store.RecoveryRequested
		}
	}
	n := 0
	for uid, count := range sides {
		if count < 2 || !fresh[uid] {
			continue
		}
		raw, _, err := r.item(ctx, "chat:"+uid)
		if errors.Is(err, media.ErrNotFound) {
			continue
		}
		if err != nil {
			return n, err
		}
		if err := r.send(ctx, "chat:"+uid, raw); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (r *rescuer) send(ctx context.Context, name string, raw []byte) error {
	return r.client.do(ctx, http.MethodPut, "/rescue/items/"+url.PathEscape(name), raw, nil)
}

// Printable keeps names chosen by others from playing with the terminal.
func Printable(s string) string {
	return strings.Map(func(c rune) rune {
		if c < ' ' || (c >= 0x7f && c < 0xa0) || (c >= 0x202a && c <= 0x202e) || (c >= 0x2066 && c <= 0x2069) {
			return -1
		}
		return c
	}, s)
}
