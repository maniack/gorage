package store

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// ErrDuplicate is returned when a unique constraint is violated.
var ErrDuplicate = errors.New("duplicate")

// InTx runs fn in a transaction; fn receives a DB bound to it. Raw pgx (Pool)
// is not part of the transaction.
func (db *DB) InTx(ctx context.Context, fn func(tx *DB) error) error {
	err := db.Gorm.WithContext(ctx).Transaction(func(gtx *gorm.DB) error {
		return fn(&DB{Pool: db.Pool, SQL: db.SQL, Gorm: gtx})
	})
	if err != nil {
		return fmt.Errorf("transaction: %w", err)
	}
	return nil
}

func translate(err error, what string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	}
	return fmt.Errorf("%s: %w", what, err)
}
