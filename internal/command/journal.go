package command

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/maniack/gorage/internal/store"
)

// journalVerifier re-checks every community's moderation journal chain
// (DESIGN §10.3) as a daily interval job: a broken chain is logged as an
// error and counted in a gauge to alert on. The job runs on one replica,
// so alert on the maximum across replicas.
type journalVerifier struct {
	db     *store.DB
	broken prometheus.Gauge
	logger *slog.Logger
}

func newJournalVerifier(db *store.DB, reg prometheus.Registerer, logger *slog.Logger) *journalVerifier {
	v := &journalVerifier{
		db: db,
		broken: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gorage_mod_journal_broken_communities",
			Help: "Communities whose moderation journal hash chain failed the last verification.",
		}),
		logger: logger,
	}
	reg.MustRegister(v.broken)
	return v
}

// run returns the number of broken journals.
func (v *journalVerifier) run(ctx context.Context) (int, error) {
	ids, err := v.db.JournalCommunities(ctx)
	if err != nil {
		return 0, err
	}
	bad := 0
	for _, id := range ids {
		at, err := v.db.VerifyJournal(ctx, id)
		if err != nil {
			return 0, err
		}
		if at != 0 {
			bad++
			v.logger.ErrorContext(ctx, "moderation journal does not verify", "community_id", id, "entry_id", at)
		}
	}
	v.broken.Set(float64(bad))
	v.logger.InfoContext(ctx, "moderation journals verified", "communities", len(ids), "broken", bad)
	return bad, nil
}
