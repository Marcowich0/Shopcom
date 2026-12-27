//go:build !e2e

package main

import (
	"context"
	"log/slog"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/config"
	"github.com/Marcowich0/Shopcom/internal/currency"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/parcel/claude"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/aliexpress"
	"github.com/Marcowich0/Shopcom/internal/shop/avcables"
	"github.com/Marcowich0/Shopcom/internal/shop/bambulab"
	"github.com/Marcowich0/Shopcom/internal/shop/computersalg"
	"github.com/Marcowich0/Shopcom/internal/shop/farnell"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
	"github.com/Marcowich0/Shopcom/internal/shop/power"
	"github.com/Marcowich0/Shopcom/internal/shop/proshop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// internet connects the app to the real shops. It is the one place that lists them.
func internet(cfg config.Config, db *store.Store, log *slog.Logger) app.Internet {
	client := fetch.New(fetch.Options{})
	atPower := power.New(client, cfg.Data)
	atPower.Prepare() // so that the first search finds its product list ready
	return app.Internet{
		// The first that handles a link reads it, so the generic reader is last.
		Shops: shop.NewRegistry(
			proshop.New(client),
			atPower,
			computersalg.New(client),
			avcables.New(client, cfg.UCPProfileURL),
			bambulab.New(client),
			aliexpress.New(client),
			farnell.New(client, key(db, log, farnell.ID)),
			generic.New(client),
		),
		Get:   client.Get,
		Rates: func(ctx context.Context) (currency.Rates, error) { return currency.Fetch(ctx, client) },
		Shipping: map[string]shop.ShippingRule{
			avcables.ID: avcables.DefaultShipping,
			bambulab.ID: bambulab.DefaultShipping,
		},
		Keys: map[string]string{farnell.ID: farnell.ID},
		Off:  map[string]bool{avcables.ID: cfg.UCPProfileURL == ""},

		ReadMail: claude.New(key(db, log, app.AnthropicKey)),
	}
}
