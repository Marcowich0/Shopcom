package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// Shop is a shop in the settings.
type Shop struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Group               shop.Group `json:"group"`
	ReadsLinks          bool       `json:"readsLinks"`
	Searches            bool       `json:"searches"`
	NeedsKey            bool       `json:"needsKey"`
	HasKey              bool       `json:"hasKey"`
	ShippingFeeDKK      *int64     `json:"shippingFeeDkk"`
	FreeShippingFromDKK *int64     `json:"freeShippingFromDkk"`
	ShippingRuleSource  *string    `json:"shippingRuleSource"`
	LastError           *string    `json:"lastError"`
	RetryAt             *time.Time `json:"retryAt"`
}

// Key says whether an API key is stored. Hint is its last characters.
type Key struct {
	Set  bool    `json:"set"`
	Hint *string `json:"hint"`
}

// Settings is everything on the settings screen.
type Settings struct {
	Shops []Shop         `json:"shops"`
	Keys  map[string]Key `json:"keys"`
	Rates struct {
		Date *string `json:"date"`
	} `json:"rates"`
	Version string `json:"version"`
}

func (a *App) shop(tx *store.Tx, s store.Shop) (Shop, error) {
	out := Shop{ID: s.ID, Name: s.Name, Group: shop.GroupCompare, LastError: text(s.LastError), RetryAt: moment(s.RetryAt)}
	if c := a.Internet.Shops.ByID(s.ID); c != nil {
		_, searches := c.(shop.Searcher)
		out.Searches = searches && !a.Internet.Off[s.ID]
		out.Group, out.ReadsLinks = c.Group(), true
	} else {
		_, out.ReadsLinks = generic.ShopName(s.ID)
	}
	if name, needs := a.Internet.Keys[s.ID]; needs {
		key, err := tx.Key(name)
		if err != nil {
			return out, err
		}
		out.NeedsKey, out.HasKey = true, key != ""
	}
	if s.Fee != nil {
		out.ShippingFeeDKK, out.FreeShippingFromDKK, out.ShippingRuleSource = s.Fee, s.FreeFrom, text("user")
	} else if r, ok := a.pricer().stated(a.Internet.Shipping[s.ID]); ok {
		out.ShippingFeeDKK, out.FreeShippingFromDKK, out.ShippingRuleSource = &r.Fee, r.FreeFrom, text("shop")
	}
	return out, nil
}

// Settings returns the shops and the state of keys and rates.
func (a *App) Settings(ctx context.Context) (Settings, error) {
	out := Settings{Shops: []Shop{}, Keys: map[string]Key{}, Version: a.Version}
	out.Rates.Date = text(a.rates.get().Date)
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		shops, err := tx.Shops()
		if err != nil {
			return err
		}
		for _, s := range shops {
			v, err := a.shop(tx, s)
			if err != nil {
				return err
			}
			out.Shops = append(out.Shops, v)
		}
		names := []string{AnthropicKey}
		for _, name := range a.Internet.Keys {
			names = append(names, name)
		}
		for _, name := range names {
			v, err := tx.Key(name)
			if err != nil {
				return err
			}
			k := Key{Set: v != ""}
			if k.Set {
				k.Hint = text("…" + v[max(0, len(v)-4):])
			}
			out.Keys[name] = k
		}
		return nil
	})
	return out, err
}

// SetShipping sets Marc's shipping rule for a shop. With both nil, the shop's own rule
// counts again, if it has one.
func (a *App) SetShipping(ctx context.Context, shopID string, fee, freeFrom *int64) (Shop, error) {
	if fee == nil && freeFrom != nil {
		return Shop{}, invalid("A free shipping limit needs a shipping fee.")
	}
	for _, v := range []*int64{fee, freeFrom} {
		if v != nil {
			if err := checkAmount(*v); err != nil {
				return Shop{}, err
			}
		}
	}
	var out Shop
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		if err := tx.SetShippingRule(shopID, fee, freeFrom); err != nil {
			return err
		}
		s, err := tx.Shop(shopID)
		if err != nil {
			return err
		}
		out, err = a.shop(tx, s)
		return err
	})
	return out, missing("The shop", err)
}

// SetKey stores an API key, or removes it if value is "". With a new key, the shop is
// asked about what is on the list, or the mails that wait are read.
func (a *App) SetKey(ctx context.Context, name, value string) error {
	value = strings.TrimSpace(value)
	if value != "" && (len(value) < 8 || len(value) > 200 || strings.ContainsFunc(value, func(r rune) bool { return r <= ' ' || r > '~' })) {
		return invalid("This does not look like an API key.")
	}
	if name == AnthropicKey {
		return a.setMailKey(ctx, value)
	}
	var shopID string
	for id, n := range a.Internet.Keys {
		if n == name {
			shopID = id
		}
	}
	if shopID == "" {
		return &Error{CodeNotFound, "There is no such key."}
	}
	_, searches := a.Internet.Shops.ByID(shopID).(shop.Searcher)
	var refresh []store.Offer
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		// What the shop said about the old key does not count for this one.
		if err := errors.Join(tx.SetKey(name, value), tx.SetShopError(shopID, "", time.Time{})); err != nil || !searches {
			return err
		}
		items, err := tx.ActiveItems()
		if err != nil {
			return err
		}
		offers, err := tx.ActiveOffers()
		if err != nil {
			return err
		}
		have := map[int64]bool{}
		for _, o := range offers {
			if o.ShopID == shopID && value != "" && a.refreshable(o) {
				refresh = append(refresh, o)
			}
			have[o.ItemID] = have[o.ItemID] || o.ShopID == shopID && o.State == store.Accepted
		}
		for _, i := range items {
			switch {
			case value == "":
				err = tx.DeleteSearch(i.ID, shopID)
			case i.Group == shop.GroupCompare && !i.NeedsChoice && !have[i.ID]:
				err = tx.QueueSearch(i.ID, shopID)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.refreshOffers(refresh, true, a.now(), func() {})
	return a.startSearches(ctx, 0)
}
