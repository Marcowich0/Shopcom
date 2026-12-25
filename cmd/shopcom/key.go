package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/Marcowich0/Shopcom/internal/store"
)

// key returns a function that reads an API key each time it is needed, so that a new
// one works at once.
func key(db *store.Store, log *slog.Logger, name string) func() string {
	return func() (value string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := db.View(ctx, func(tx *store.Tx) (err error) {
			value, err = tx.Key(name)
			return err
		})
		if err != nil {
			log.Error("an API key could not be read", "key", name, "error", err)
		}
		return value
	}
}
