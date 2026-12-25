package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/currency"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	// freshFor is how long a price counts as current.
	freshFor = 48 * time.Hour
	// maxPrice is the highest price that is believed, 10 million kr. It keeps every
	// sum far away from overflow.
	maxPrice    = 10_000_000_00
	maxQuantity = 999

	ratesFor   = 12 * time.Hour // how old rates may get before they are fetched again
	ratesRetry = time.Hour
	ratesKey   = "rates"
)

// pricer turns stored prices into what Marc pays: DKK with VAT.
type pricer struct {
	rates currency.Rates
	now   time.Time
}

func (a *App) pricer() pricer { return pricer{rates: a.rates.get(), now: a.now()} }

// dkk converts m to øre with VAT. ok is false if there is no exchange rate for it.
func (p pricer) dkk(m shop.Money, vatIncluded bool) (amount int64, ok bool) {
	if !vatIncluded {
		// Converting 125 times the amount and dividing afterwards rounds hundred
		// times finer than adding VAT to a rounded amount.
		x, err := p.rates.ToDKK(shop.Money{Minor: m.Minor * 125, Currency: m.Currency})
		return (x.Minor + 50) / 100, err == nil
	}
	x, err := p.rates.ToDKK(m)
	return x.Minor, err == nil
}

// price is the price per unit of an offer that counts now.
type price struct {
	dkk      *int64
	at       time.Time
	manual   bool
	estimate bool
	found    *int64 // what the shop asks for one, if Marc's own price differs and he has not answered yet
}

// price returns the price of o for one unit when quantity units are bought. A price that
// Marc typed is the same for any quantity.
func (p pricer) price(o store.Offer, quantity int64) price {
	var found *int64
	if o.Price != nil {
		if v, ok := p.dkk(*o.Price, o.VATIncluded); ok {
			found = &v
		}
	}
	r := price{dkk: found, at: o.PriceAt}
	for _, q := range o.QuantityPrices {
		if v, ok := p.dkk(q.Price, o.VATIncluded); ok && int64(q.From) <= quantity {
			r.dkk = &v
		}
	}
	if o.ManualPrice != nil {
		r = price{dkk: o.ManualPrice, at: o.ManualAt, manual: true}
		switch {
		case found == nil:
		case *found == *o.ManualPrice:
			if o.PriceAt.After(r.at) {
				r.at = o.PriceAt // the shop confirms it
			}
		case !o.PriceDeclined:
			r.found = found
		}
	}
	if r.dkk == nil {
		r.at = time.Time{}
	}
	r.estimate = r.dkk != nil && p.now.Sub(r.at) > freshFor
	return r
}

// shipping returns the fee for one order that is stated for o, in øre with VAT.
func (p pricer) shipping(o store.Offer) *int64 {
	if o.ManualShipping != nil {
		return o.ManualShipping
	}
	if o.Shipping == nil {
		return nil
	}
	v, ok := p.dkk(*o.Shipping, o.VATIncluded)
	if !ok {
		return nil
	}
	return &v
}

// record adds the price of o for one unit to the history if it has changed.
func (p pricer) record(tx *store.Tx, o store.Offer) error {
	pr := p.price(o, 1)
	if pr.dkk == nil {
		return nil
	}
	pt := store.PricePoint{ItemID: o.ItemID, OfferID: o.ID, ShopID: o.ShopID, At: p.now, DKK: *pr.dkk}
	if pr.manual {
		pt.Price, pt.VATIncluded = shop.Money{Minor: *pr.dkk, Currency: "DKK"}, true
	} else {
		pt.Price, pt.VATIncluded = *o.Price, o.VATIncluded
	}
	return tx.AddPricePoint(pt)
}

// believable reports whether m can be a price. It bounds the value in DKK, not the
// number, since a price in yen or forints has more digits.
func believable(m *shop.Money) bool {
	return m != nil && m.Minor >= 0 && m.Minor <= 1000*maxPrice && len(m.Currency) == 3
}

// ratesState holds the last known exchange rates.
type ratesState struct {
	mu       sync.Mutex
	last     storedRates
	tried    time.Time
	fetching sync.Mutex
}

type storedRates struct {
	Rates     currency.Rates `json:"rates"`
	FetchedAt time.Time      `json:"fetched_at"`
}

func (r *ratesState) get() currency.Rates {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last.Rates
}

func (r *ratesState) stale(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return now.Sub(r.last.FetchedAt) > ratesFor && now.Sub(r.tried) > ratesRetry
}

func (a *App) loadRates(ctx context.Context) error {
	return a.Store.View(ctx, func(tx *store.Tx) error {
		s, err := tx.Setting(ratesKey)
		if err != nil || s == "" {
			return err
		}
		a.rates.mu.Lock()
		defer a.rates.mu.Unlock()
		if err := json.Unmarshal([]byte(s), &a.rates.last); err != nil {
			return fmt.Errorf("stored exchange rates: %w", err)
		}
		return nil
	})
}

// updateRates fetches new rates if the ones it has are old. If that fails, the old
// ones stay in use.
func (a *App) updateRates(ctx context.Context) {
	a.rates.fetching.Lock()
	defer a.rates.fetching.Unlock()
	now := a.now()
	if !a.rates.stale(now) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rates, err := guarded(func() (currency.Rates, error) { return a.Internet.Rates(ctx) })
	a.rates.mu.Lock()
	a.rates.tried = now
	if err == nil {
		a.rates.last = storedRates{rates, now}
	}
	a.rates.mu.Unlock()
	if err == nil {
		var b []byte
		if b, err = json.Marshal(storedRates{rates, now}); err == nil {
			err = a.Store.Update(ctx, func(tx *store.Tx) error { return tx.SetSetting(ratesKey, string(b)) })
		}
	}
	if err != nil {
		a.Log.Warn("exchange rates were not updated", "error", err)
	}
}

// needRates makes sure there are rates if p has a foreign price.
func (a *App) needRates(ctx context.Context, p shop.Product) {
	foreign := func(m *shop.Money) bool {
		if m == nil {
			return false
		}
		_, err := a.rates.get().ToDKK(*m)
		return err != nil
	}
	need := foreign(p.Price) || foreign(p.Shipping)
	for _, v := range p.Variants {
		need = need || foreign(v.Price)
	}
	if need {
		a.updateRates(ctx)
	}
}

// tooHigh reports whether m is more than anything Marc would buy, which means that the
// shop's data is wrong.
func (p pricer) tooHigh(m shop.Money, vatIncluded bool) bool {
	v, ok := p.dkk(m, vatIncluded)
	return ok && v > maxPrice
}
