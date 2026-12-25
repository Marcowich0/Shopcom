package app

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	// The daily refresh starts at a random moment in these hours of the night.
	nightStarts = 4
	nightHours  = 3

	// blockedFor is how long the daily refresh leaves a page alone that the shop
	// refused. Marc can still ask for it.
	blockedFor = 7 * 24 * time.Hour

	// A shop that could not be reached gets this many more chances the same day,
	// the first after retryAfter and each next one after twice as long.
	maxRetries = 3
	retryAfter = time.Hour
)

// Names of settings. The times are Unix milliseconds.
const (
	refreshNextKey    = "refresh_next"    // when the next daily refresh is due
	refreshStartedKey = "refresh_started" // set while a full refresh is running
	refreshLastKey    = "refresh_last"    // when the last full refresh ended
	refreshRetryKey   = "refresh_retry"   // when to try failed shops again
	refreshRetriesKey = "refresh_retries" // how often that has been done
)

func timeSetting(tx *store.Tx, name string) (time.Time, error) {
	s, err := tx.Setting(name)
	if err != nil || s == "" {
		return time.Time{}, err
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return time.UnixMilli(n).UTC(), err
}

func setTimeSetting(tx *store.Tx, name string, t time.Time) error {
	if t.IsZero() {
		return tx.SetSetting(name, "")
	}
	return tx.SetSetting(name, strconv.FormatInt(t.UnixMilli(), 10))
}

// Refresh says how far the checking of prices is. It counts offers.
type Refresh struct {
	Running bool       `json:"running"`
	Done    int        `json:"done"`
	Total   int        `json:"total"`
	LastAt  *time.Time `json:"lastAt"` // of the last refresh of everything
}

type refreshState struct {
	mu          sync.Mutex
	done, total int
	full        bool
	last        time.Time
}

// Refreshing returns the state of the refresh.
func (a *App) Refreshing() Refresh {
	r := &a.refreshes
	r.mu.Lock()
	defer r.mu.Unlock()
	return Refresh{Running: r.full || r.done < r.total, Done: r.done, Total: r.total, LastAt: moment(r.last)}
}

func (r *refreshState) begin(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done == r.total {
		r.done, r.total = 0, 0
	}
	r.total += n
}

func (r *refreshState) step() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.done++
}

// claim makes the caller the one full refresh, and returns false if there is one.
func (r *refreshState) claim() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.full {
		return false
	}
	r.full = true
	return true
}

func (r *refreshState) release(last time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.full = false
	if !last.IsZero() {
		r.last = last
	}
}

// resumeRefresh continues a full refresh that a restart cut off, and plans the first
// one on a new database. A daily refresh that was missed is found by the clock.
func (a *App) resumeRefresh(ctx context.Context) error {
	var started, last time.Time
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		next, err := timeSetting(tx, refreshNextKey)
		if err == nil && next.IsZero() {
			err = setTimeSetting(tx, refreshNextKey, a.nextNight())
		}
		if err == nil {
			started, err = timeSetting(tx, refreshStartedKey)
		}
		if err == nil {
			last, err = timeSetting(tx, refreshLastKey)
		}
		return err
	})
	if err != nil {
		return err
	}
	a.refreshes.last = last
	if !started.IsZero() {
		a.refreshes.claim()
		return a.refreshAll(ctx, started, false)
	}
	return nil
}

// nextNight returns a random time in the next night that is not today's.
func (a *App) nextNight() time.Time {
	y, m, d := a.now().In(a.Location).Date()
	return time.Date(y, m, d+1, nightStarts, 0, 0, 0, a.Location).Add(rand.N(nightHours * time.Hour))
}

// clock starts what is due, until the app stops.
func (a *App) clock() {
	t := time.NewTicker(a.Tick)
	defer t.Stop()
	for {
		if a.rates.stale(a.now()) {
			a.lanes.add("rates", false, a.updateRates)
		}
		if err := errors.Join(a.runDue(a.ctx), a.retrySearches(a.ctx)); err != nil && a.ctx.Err() == nil {
			a.Log.Error("scheduled work could not start", "error", err)
		}
		select {
		case <-t.C:
		case <-a.ctx.Done():
			return
		}
	}
}

func (a *App) runDue(ctx context.Context) error {
	var next, retry time.Time
	err := a.Store.View(ctx, func(tx *store.Tx) (err error) {
		if next, err = timeSetting(tx, refreshNextKey); err == nil {
			retry, err = timeSetting(tx, refreshRetryKey)
		}
		return err
	})
	if err != nil {
		return err
	}
	now := a.now()
	switch {
	case !next.IsZero() && !now.Before(next):
		_, err = a.startRefresh(ctx, false)
	case !retry.IsZero() && !now.Before(retry):
		err = a.retryFailed(ctx)
	}
	return err
}

// RefreshAll checks every offer of every item on the list. If that is already being
// done, nothing new starts.
func (a *App) RefreshAll(ctx context.Context) (Refresh, error) { return a.startRefresh(ctx, true) }

func (a *App) startRefresh(ctx context.Context, asked bool) (Refresh, error) {
	if !a.refreshes.claim() {
		return a.Refreshing(), nil
	}
	started := a.now()
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		return errors.Join(
			setTimeSetting(tx, refreshStartedKey, started),
			setTimeSetting(tx, refreshNextKey, a.nextNight()),
			setTimeSetting(tx, refreshRetryKey, time.Time{}),
			tx.SetSetting(refreshRetriesKey, ""),
			tx.RetryImages(started.Add(-retryImagesAfter)),
			tx.DeleteUnusedImages(),
		)
	})
	if err == nil {
		err = a.refreshAll(ctx, started, asked)
	} else {
		a.refreshes.release(time.Time{})
	}
	return a.Refreshing(), err
}

// refreshAll queues every offer that was not checked since started. The caller has
// claimed the refresh.
func (a *App) refreshAll(ctx context.Context, started time.Time, asked bool) error {
	var offers []store.Offer
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		all, err := tx.ActiveOffers()
		if err != nil {
			return err
		}
		for _, o := range all {
			blocked := o.ErrorCode == CodeBlocked && a.now().Sub(o.CheckedAt) < blockedFor
			if a.refreshable(o) && o.CheckedAt.Before(started) && (asked || !blocked) {
				offers = append(offers, o)
			}
		}
		return a.requeueFailed(tx)
	})
	if err != nil {
		a.refreshes.release(time.Time{})
		return err
	}
	if err := a.startSearches(ctx, 0); err != nil {
		a.Log.Error("failed searches could not be started again", "error", err)
	}
	a.refreshOffers(offers, false, started, func() {
		now := a.now()
		err := a.Store.Update(a.ctx, func(tx *store.Tx) error {
			return errors.Join(
				setTimeSetting(tx, refreshStartedKey, time.Time{}),
				setTimeSetting(tx, refreshLastKey, now),
				a.planRetry(tx),
			)
		})
		if err != nil && a.ctx.Err() == nil {
			a.Log.Error("the end of the refresh could not be saved", "error", err)
		}
		a.refreshes.release(now)
	})
	return nil
}

// refreshable reports whether there is a page to check for o.
func (a *App) refreshable(o store.Offer) bool {
	if o.State == store.Rejected || o.URL == "" {
		return false
	}
	u, err := url.Parse(o.URL)
	return err == nil && a.Internet.Shops.For(u) != nil
}

// refreshOffers checks offers in the background and calls after when all are done. One
// that was checked since asked in the meantime is skipped.
func (a *App) refreshOffers(offers []store.Offer, urgent bool, asked time.Time, after func()) {
	if len(offers) == 0 {
		after()
		return
	}
	a.refreshes.begin(len(offers))
	var mu sync.Mutex
	left := len(offers)
	for _, o := range offers {
		a.lanes.add(o.ShopID, urgent, func(ctx context.Context) {
			defer func() {
				if ctx.Err() != nil {
					return // cut off; the next start continues
				}
				mu.Lock()
				left--
				last := left == 0
				mu.Unlock()
				if last {
					after()
				}
				a.refreshes.step()
			}()
			if err := a.refreshOffer(ctx, o.ID, asked); err != nil && ctx.Err() == nil {
				a.Log.Error("a price could not be saved", "offer", o.ID, "error", err)
			}
		})
	}
}

// RefreshItem checks the prices of one item.
func (a *App) RefreshItem(ctx context.Context, id int64) (Item, error) {
	item, err := a.Item(ctx, id)
	if err != nil {
		return Item{}, err
	}
	var offers []store.Offer
	err = a.Store.View(ctx, func(tx *store.Tx) error {
		all, err := tx.OffersOf(id)
		for _, o := range all {
			if a.refreshable(o) {
				offers = append(offers, o)
			}
		}
		return err
	})
	if err != nil {
		return Item{}, err
	}
	a.refreshOffers(offers, true, a.now(), func() {})
	return item, nil
}

func (a *App) refreshOffer(ctx context.Context, id int64, asked time.Time) error {
	var o store.Offer
	err := a.Store.View(ctx, func(tx *store.Tx) (err error) {
		o, err = tx.ActiveOffer(id)
		return err
	})
	if errors.Is(err, store.ErrNotFound) || err == nil && (o.State == store.Rejected || !o.CheckedAt.Before(asked)) {
		return nil
	}
	if err != nil {
		return err
	}
	u, err := url.Parse(o.URL)
	if err != nil {
		return err
	}
	r, failure := a.read(ctx, u, refreshTimeout)
	if ctx.Err() != nil {
		return nil
	}
	err = a.Store.Update(ctx, func(tx *store.Tx) error {
		if o, err = tx.ActiveOffer(id); err != nil {
			return err
		}
		i, err := tx.ActiveItem(o.ItemID)
		if err != nil {
			return err
		}
		return a.saveRefresh(tx, i, o, r, failure)
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil // bought or deleted meanwhile
	}
	return err
}

// saveRefresh stores what a page shows now. If it could not be read, the old price
// stays and the problem is shown with it.
func (a *App) saveRefresh(tx *store.Tx, i store.Item, o store.Offer, r reading, failure *problem) error {
	pr := a.pricer()
	o.CheckedAt, o.Error, o.ErrorCode = pr.now, "", ""
	if err := noteShop(tx, o.ShopID, failure); err != nil {
		return err
	}
	if failure != nil {
		o.Error, o.ErrorCode = failure.message, failure.code
		if failure.code == CodeNotFound {
			o.Stock, o.ManualStock = shop.StockOut, false // a page that is gone sells nothing
		}
		return tx.UpdateOffer(o)
	}
	p := r.product
	if len(p.Variants) > 0 && (i.NeedsChoice || o.VariantID != "") && o.Source == store.FromLink {
		if err := a.saveVariants(tx, i.ID, p); err != nil {
			return err
		}
	}
	if p.Price == nil && len(p.Variants) > 0 && !i.NeedsChoice {
		if o.VariantID != "" || o.Variant != "" {
			p = pickVariant(p, o)
		} else {
			p.Stock = shop.StockUnknown // it is about all variants, not Marc's
		}
	}
	hadPrice, wasNew := o.Price != nil, !isUsed(o)
	if err := apply(tx, &o, p, r.partial, pr.now); err != nil {
		return err
	}
	if wasNew && isUsed(o) && o.Source == store.FromSearch && o.State == store.Accepted {
		// Shopcom accepted it by itself as new, so now Marc has to say.
		_, answered, err := tx.Answer(o)
		if err != nil {
			return err
		}
		if !answered {
			o.State, o.MatchReason = store.Suggested, "The shop now sells it as used or refurbished"
		}
	}
	if hadPrice && p.Price == nil && o.ManualPrice == nil && o.Stock != shop.StockOut {
		o.Error, o.ErrorCode = "The shop shows no price now. This is the last one seen.", CodeNotProduct
	}
	return errors.Join(tx.UpdateOffer(o), pr.record(tx, o))
}

func isUsed(o store.Offer) bool { return match.Used(o.Name) || match.Used(o.Variant) }

// pickVariant returns the chosen variant of o out of a page that lists them all.
func pickVariant(p shop.Product, o store.Offer) shop.Product {
	for _, v := range p.Variants {
		if v.ID == o.VariantID || o.VariantID == "" && v.Name == o.Variant {
			p.Price, p.Stock, p.EAN, p.MPN, p.Image = v.Price, v.Stock, v.EAN, v.MPN, v.Image
			return p
		}
	}
	p.Stock = shop.StockOut // the shop no longer lists it
	return p
}

// requeueFailed asks again for the searches that failed.
func (a *App) requeueFailed(tx *store.Tx) error {
	searches, err := tx.ActiveSearches()
	if err != nil {
		return err
	}
	for _, s := range searches {
		if s.State == store.Failed {
			if err := tx.QueueSearch(s.ItemID, s.ShopID); err != nil {
				return err
			}
		}
	}
	return nil
}

func passing(code string) bool { return problem{code: code}.passing() }

// planRetry plans another try, if shops could not be reached and there are tries left.
func (a *App) planRetry(tx *store.Tx) error {
	s, err := tx.Setting(refreshRetriesKey)
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(s) // "" is 0
	offers, err := tx.ActiveOffers()
	if err != nil {
		return err
	}
	failed := false
	for _, o := range offers {
		failed = failed || a.refreshable(o) && passing(o.ErrorCode)
	}
	if !failed || n >= maxRetries {
		return setTimeSetting(tx, refreshRetryKey, time.Time{})
	}
	return errors.Join(
		tx.SetSetting(refreshRetriesKey, strconv.Itoa(n+1)),
		setTimeSetting(tx, refreshRetryKey, a.now().Add(retryAfter<<n)),
	)
}

// retryFailed checks the offers again whose shop could not be reached.
func (a *App) retryFailed(ctx context.Context) error {
	var offers []store.Offer
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		all, err := tx.ActiveOffers()
		if err != nil {
			return err
		}
		for _, o := range all {
			if a.refreshable(o) && passing(o.ErrorCode) {
				offers = append(offers, o)
			}
		}
		return setTimeSetting(tx, refreshRetryKey, time.Time{})
	})
	if err != nil {
		return err
	}
	a.refreshOffers(offers, false, a.now(), func() {
		if err := a.Store.Update(a.ctx, a.planRetry); err != nil && a.ctx.Err() == nil {
			a.Log.Error("the next try could not be planned", "error", err)
		}
	})
	return nil
}
