package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"

	"github.com/maniack/gorage/internal/store"
)

// newHandoverCode is six random digits: easy to read out, and with
// store.HandoverTries hopeless to guess.
func newHandoverCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("hand-over code: %w", err)
	}
	return fmt.Sprintf("%06d", n), nil
}

// ErrWrongCode: the hand-over code does not match, or no longer works.
var ErrWrongCode = errors.New("wrong hand-over code")

// HandOver completes a deal by the code the buyer showed to the seller when
// they got the item. It stands for both confirmations.
func (s *Deals) HandOver(ctx context.Context, p Principal, dealID int64, code string) (DealView, error) {
	wrong := false
	err := s.db.InTx(ctx, func(tx *store.DB) error {
		d, l, err := s.partyDeal(ctx, tx, p, dealID, true)
		if err != nil {
			return err
		}
		if l.SellerID != p.User.ID {
			return ErrForbidden // the buyer's own code proves nothing
		}
		if d.Status != store.DealReserved {
			return ErrConflict
		}
		if !d.CodeWorks() || subtle.ConstantTimeCompare([]byte(*d.HandoverCode), []byte(code)) != 1 {
			wrong = true // the attempt must be counted: no error here
			return tx.CountHandoverAttempt(ctx, d.ID)
		}
		now := s.now()
		if err := tx.ConfirmMeeting(ctx, d.ID, now); err != nil {
			return err
		}
		return finishDeal(ctx, tx, d, l, false, now)
	})
	if err != nil {
		return DealView{}, err
	}
	if wrong {
		return DealView{}, ErrWrongCode
	}
	return s.Get(ctx, p, dealID)
}
