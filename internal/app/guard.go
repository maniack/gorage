package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// GuardConfig tunes the anti-scraping guard (DESIGN §2 "Identity and
// anti-scraping"). Limits are per user and per process: with N replicas a
// user gets up to N times the rate, which is still far from a full crawl.
type GuardConfig struct {
	ReadsPerMinute  int // sustained rate of guarded reads; 0 disables the limit
	Burst           int
	ScrapeThreshold int // distinct listings+profiles per hour that alert moderators; 0 disables
}

// Guard rate-limits reads of other people's data and notices crawling.
type Guard struct {
	cfg    GuardConfig
	db     *store.DB
	logger *slog.Logger
	now    func() time.Time

	mu        sync.Mutex
	visitors  map[int64]*visitor
	lastSweep time.Time
}

type visitor struct {
	limiter  *rate.Limiter
	window   time.Time // start of the current one-hour window
	seen     map[string]struct{}
	reported bool // already reported in this window
	lastSeen time.Time
}

const (
	scrapeWindow = time.Hour
	visitorIdle  = 2 * scrapeWindow
)

func NewGuard(db *store.DB, cfg GuardConfig, logger *slog.Logger) *Guard {
	return &Guard{cfg: cfg, db: db, logger: logger, now: time.Now, visitors: map[int64]*visitor{}}
}

// SetClock replaces the time source (tests).
func (g *Guard) SetClock(now func() time.Time) { g.now = now }

// SetConfig replaces the limits and forgets every visitor (tests).
func (g *Guard) SetConfig(cfg GuardConfig) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg, g.visitors = cfg, map[int64]*visitor{}
}

// visitorLocked returns userID's state, creating it and sweeping idle ones.
func (g *Guard) visitorLocked(userID int64, now time.Time) *visitor {
	if now.Sub(g.lastSweep) > time.Minute {
		for id, v := range g.visitors {
			if now.Sub(v.lastSeen) > visitorIdle {
				delete(g.visitors, id)
			}
		}
		g.lastSweep = now
	}
	v, ok := g.visitors[userID]
	if !ok {
		lim := rate.NewLimiter(rate.Inf, 0)
		if g.cfg.ReadsPerMinute > 0 {
			lim = rate.NewLimiter(rate.Limit(float64(g.cfg.ReadsPerMinute)/60), max(1, g.cfg.Burst))
		}
		v = &visitor{limiter: lim, window: now, seen: map[string]struct{}{}}
		g.visitors[userID] = v
	}
	v.lastSeen = now
	return v
}

// Allow takes one guarded read from userID's budget. When it is exhausted it
// returns false and how long to wait.
func (g *Guard) Allow(userID int64) (bool, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	r := g.visitorLocked(userID, now).limiter.ReserveN(now, 1)
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now) // a refused read must not eat into the future budget
		return false, d
	}
	return true, 0
}

// Viewed records that p opened a listing ("l") or a profile ("u"). Crossing
// the threshold of distinct items within an hour notifies the moderators of
// p's communities, once per window (and once a day per moderator, via the
// outbox dedupe key, across replicas).
func (g *Guard) Viewed(ctx context.Context, p Principal, kind string, id int64) {
	if g.cfg.ScrapeThreshold <= 0 || p.IsAdmin {
		return
	}
	g.mu.Lock()
	now := g.now()
	v := g.visitorLocked(p.User.ID, now)
	if now.Sub(v.window) >= scrapeWindow {
		v.window, v.seen, v.reported = now, map[string]struct{}{}, false
	}
	v.seen[fmt.Sprintf("%s%d", kind, id)] = struct{}{}
	count := len(v.seen)
	report := count >= g.cfg.ScrapeThreshold && !v.reported
	if report {
		v.reported = true
	}
	g.mu.Unlock()

	if !report {
		return
	}
	g.logger.WarnContext(ctx, "possible scraping", "user_id", p.User.ID, "distinct_views", count)
	// Detached from the request: the reader may well disconnect, the alert
	// must still be written.
	ctx = context.WithoutCancel(ctx)
	if err := g.report(ctx, p.User, count, now); err != nil {
		g.logger.ErrorContext(ctx, "report possible scraping", "user_id", p.User.ID, "error", err)
	}
}

func (g *Guard) report(ctx context.Context, u store.User, count int, now time.Time) error {
	return g.db.InTx(ctx, func(tx *store.DB) error {
		cids, err := tx.ActiveCommunityIDs(ctx, u.ID)
		if err != nil {
			return err
		}
		day := now.UTC().Format(time.DateOnly)
		for _, cid := range cids {
			c, err := tx.CommunityByID(ctx, cid)
			if err != nil {
				return err
			}
			mods, err := tx.ModeratorIDs(ctx, cid)
			if err != nil {
				return err
			}
			for _, mod := range mods {
				if mod == u.ID {
					continue
				}
				data := map[string]any{"Member": u.DisplayName, "MemberID": u.ID, "Community": c.Title, "Count": count}
				key := fmt.Sprintf("scrape:%d:%d:%s", u.ID, mod, day)
				if err := notify.Enqueue(ctx, tx.Gorm, mod, notify.SuspiciousActivity, data, key); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
