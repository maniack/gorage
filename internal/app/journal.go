package app

import (
	"context"

	"github.com/maniack/gorage/internal/store"
)

// JournalView is a community's moderation journal and whether its hash
// chain verifies.
type JournalView struct {
	Entries  []store.JournalEntry
	Verified bool
}

// journalLimit: the journal page shows the latest entries; verification
// always walks the whole chain.
const journalLimit = 200

// Journal is readable by active members (and instance admins); pending
// members do not see it yet.
func (s *Communities) Journal(ctx context.Context, p Principal, communityID int64) (JournalView, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return JournalView{}, err
	}
	if !a.active() && !a.admin {
		return JournalView{}, ErrForbidden
	}
	entries, err := s.db.Journal(ctx, communityID, journalLimit)
	if err != nil {
		return JournalView{}, err
	}
	broken, err := s.db.VerifyJournal(ctx, communityID)
	if err != nil {
		return JournalView{}, err
	}
	return JournalView{Entries: entries, Verified: broken == 0}, nil
}
