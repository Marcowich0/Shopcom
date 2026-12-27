//go:build e2e

package main

import (
	"log/slog"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/app/fakeshops"
	"github.com/Marcowich0/Shopcom/internal/config"
	"github.com/Marcowich0/Shopcom/internal/shop/farnell"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// internet replaces every shop with one that is built in. This file is only part of a
// build with the tag e2e, for the browser tests and for working on the web app.
func internet(_ config.Config, db *store.Store, log *slog.Logger) app.Internet {
	return fakeshops.Internet(key(db, log, farnell.ID), key(db, log, app.AnthropicKey))
}
