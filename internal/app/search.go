package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	// searchTimeout is long because a shop may need its page list downloaded first.
	searchTimeout = 5 * time.Minute
	// maxSuggestions is how many questions one shop may give Marc about one item.
	maxSuggestions = 3

	// A search that failed because the shop could not be reached is tried again by
	// itself this often, first after retrySearchAfter and then after twice as long.
	maxSearchRetries = 5
	retrySearchAfter = 5 * time.Minute
)

// searchable returns the shops that can be searched now.
func (a *App) searchable(tx *store.Tx) ([]shop.Searcher, error) {
	var out []shop.Searcher
	for _, s := range a.Internet.Shops.Searchers() {
		if a.Internet.Off[s.ID()] {
			continue
		}
		if name, needs := a.Internet.Keys[s.ID()]; needs {
			key, err := tx.Key(name)
			if err != nil {
				return nil, err
			}
			if key == "" {
				continue
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// queueSearches asks for i at every searchable shop that Marc has not already chosen
// a product at.
func (a *App) queueSearches(tx *store.Tx, i store.Item) error {
	return a.queueWhere(tx, i, func(o store.Offer) bool { return o.State == store.Accepted && o.Source != store.FromSearch })
}

// queueUnmatched asks again at the shops where i has not been found for certain.
func (a *App) queueUnmatched(tx *store.Tx, i store.Item) error {
	return a.queueWhere(tx, i, func(o store.Offer) bool { return o.State == store.Accepted })
}

func (a *App) queueWhere(tx *store.Tx, i store.Item, settled func(store.Offer) bool) error {
	if i.Group != shop.GroupCompare || i.NeedsChoice {
		return nil
	}
	offers, err := tx.OffersOf(i.ID)
	if err != nil {
		return err
	}
	done := map[string]bool{}
	for _, o := range offers {
		done[o.ShopID] = done[o.ShopID] || settled(o)
	}
	shops, err := a.searchable(tx)
	if err != nil {
		return err
	}
	for _, s := range shops {
		if !done[s.ID()] {
			if err := tx.QueueSearch(i.ID, s.ID()); err != nil {
				return err
			}
		}
	}
	return nil
}

// resumeSearches starts the searches that are waiting in the database.
func (a *App) resumeSearches(ctx context.Context) error {
	return a.startSearches(ctx, 0)
}

// startSearches hands the waiting searches for one item, or for all if itemID is 0, to
// the lanes. A search that is handed over twice runs once.
func (a *App) startSearches(ctx context.Context, itemID int64) error {
	var searches []store.Search
	err := a.Store.View(ctx, func(tx *store.Tx) (err error) {
		if itemID == 0 {
			searches, err = tx.ActiveSearches()
		} else {
			searches, err = tx.SearchesOf(itemID)
		}
		return err
	})
	if err != nil {
		return err
	}
	for _, s := range searches {
		if s.State == store.Searching {
			a.lanes.add(s.ShopID, true, func(ctx context.Context) { a.search(ctx, s.ItemID, s.ShopID) })
		}
	}
	return nil
}

// retrySearches starts the failed searches whose time has come.
func (a *App) retrySearches(ctx context.Context) error {
	now := a.now()
	due := false
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		searches, err := tx.ActiveSearches()
		for _, s := range searches {
			due = due || s.State == store.Failed && !s.RetryAt.IsZero() && !now.Before(s.RetryAt)
		}
		return err
	})
	if err != nil || !due {
		return err
	}
	if err := a.Store.Update(ctx, func(tx *store.Tx) error { return tx.RetrySearches(now) }); err != nil {
		return err
	}
	return a.startSearches(ctx, 0)
}

// search looks for an item at one shop, until the answer fits what is known about the
// item: other shops may add a barcode while this one is busy.
func (a *App) search(ctx context.Context, itemID int64, shopID string) {
	for ctx.Err() == nil {
		done, err := a.searchOnce(ctx, itemID, shopID)
		if err != nil && ctx.Err() == nil {
			a.Log.Error("search could not be saved", "item", itemID, "shop", shopID, "error", err)
		}
		if done || err != nil {
			return
		}
	}
}

func (a *App) searchOnce(ctx context.Context, itemID int64, shopID string) (done bool, err error) {
	var i store.Item
	var s store.Search
	err = a.Store.View(ctx, func(tx *store.Tx) (err error) {
		if s, err = tx.ActiveSearch(itemID, shopID); err != nil {
			return err
		}
		i, err = tx.ActiveItem(itemID)
		return err
	})
	if errors.Is(err, store.ErrNotFound) || err == nil && s.State != store.Searching {
		return true, nil // bought, deleted, or already done
	}
	if err != nil {
		return false, err
	}

	var products []shop.Product
	searcher, ok := a.Internet.Shops.ByID(shopID).(shop.Searcher)
	if ok {
		sctx, cancel := context.WithTimeout(ctx, searchTimeout)
		products, err = guarded(func() ([]shop.Product, error) { return searcher.Search(sctx, query(i)) })
		cancel()
		if ctx.Err() != nil {
			return false, nil // stopping; the search stays in the queue
		}
		for _, p := range products {
			a.needRates(ctx, p)
		}
	} else {
		err = shop.ErrNeedsKey // the shop can no longer be searched
	}

	var failure *problem
	if err != nil && !errors.Is(err, shop.ErrNotFound) && len(products) == 0 {
		p := a.describe(shopID, err)
		failure = &p
		a.Log.Info("search failed", "item", itemID, "shop", shopID, "code", p.code, "error", err)
	}
	learned := false
	err = a.Store.Update(ctx, func(tx *store.Tx) (err error) {
		done, learned, err = a.saveSearch(tx, s, products, failure)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return true, nil // bought or deleted meanwhile
	}
	if err == nil && learned {
		err = a.startSearches(ctx, itemID)
	}
	return done, err
}

// saveSearch judges what a shop returned and stores it. learned is true if there are now
// other searches to start.
func (a *App) saveSearch(tx *store.Tx, s store.Search, products []shop.Product, failure *problem) (done, learned bool, err error) {
	i, err := tx.ActiveItem(s.ItemID)
	if err != nil {
		return false, false, err
	}
	if failure != nil && failure.code == CodeNeedsKey && !failure.keyRefused {
		return true, false, tx.DeleteSearch(s.ItemID, s.ShopID)
	}
	if err := noteShop(tx, s.ShopID, failure); err != nil {
		return false, false, err
	}
	if failure != nil {
		s.State, s.Error, s.ErrorCode = store.Failed, failure.message, failure.code
		if failure.passing() && s.Tries < maxSearchRetries {
			s.RetryAt = a.now().Add(retrySearchAfter << s.Tries)
			if failure.retryAt.After(s.RetryAt) {
				s.RetryAt = failure.retryAt
			}
		}
		done, err = tx.FinishSearch(s)
		return done, false, err
	}

	before := i
	if err := a.saveCandidates(tx, &i, s.ShopID, products); err != nil {
		return false, false, err
	}
	if learned, err = a.judge(tx, &i); err != nil {
		return false, false, err
	}
	offers, err := tx.OffersOf(i.ID)
	if err != nil {
		return false, false, err
	}
	s.State = store.None
	for _, o := range offers {
		if o.ShopID == s.ShopID && o.State != store.Rejected {
			s.State = store.Found
		}
	}
	if done, err = tx.FinishSearch(s); err != nil {
		return false, false, err
	}
	// The shops are also asked again if i had learned a code from a wrong product.
	if news := learned || i.EAN != before.EAN || i.MPN != before.MPN; news {
		return done, true, a.queueUnmatched(tx, i)
	}
	return done, false, nil
}

// saveCandidates stores the products a shop returned that are or may be i.
func (a *App) saveCandidates(tx *store.Tx, i *store.Item, shopID string, products []shop.Product) error {
	pr := a.pricer()
	have, err := tx.OffersOf(i.ID)
	if err != nil {
		return err
	}
	certain := false
	var maybe []store.Offer
	for _, p := range products {
		p = pr.clean(p)
		if p.URL == "" || p.Name == "" {
			continue
		}
		if known := find(have, shopID, p.URL, p.Variant); known != nil {
			gone, err := renew(tx, known, p, false, pr.now)
			if err != nil {
				return err
			}
			if !gone {
				if err := errors.Join(tx.UpdateOffer(*known), pr.record(tx, *known)); err != nil {
					return err
				}
				certain = certain || known.State == store.Accepted
				continue
			}
			// The link now leads to another product, which may or may not be i.
			if learnedFrom(*i, known.ID) {
				unlearn(i)
			}
			if err := tx.DeleteOffer(known.ID); err != nil {
				return err
			}
			id := known.ID
			have = slices.DeleteFunc(have, func(o store.Offer) bool { return o.ID == id })
		}
		r := match.Compare(query(*i), p)
		if r.Verdict == match.Different {
			continue
		}
		o, err := a.newOffer(tx, i.ID, reading{product: p, shopID: shopID}, "", pr.now)
		if err != nil {
			return err
		}
		o.Source, o.MatchReason = store.FromSearch, r.Reason
		answer, known, err := tx.Answer(o)
		if err != nil {
			return err
		}
		switch {
		case known && !answer:
			continue // Marc said no
		case known || r.Verdict == match.Same:
			o.State = store.Accepted
			if err := pr.insert(tx, &o); err != nil {
				return err
			}
			have = append(have, o)
			certain = true
		default:
			o.State = store.Suggested
			maybe = append(maybe, o)
		}
	}
	// Once the product itself is found, look-alikes at the same shop are only noise.
	if certain {
		return nil
	}
	for n := range maybe {
		if n == maxSuggestions {
			break
		}
		if find(have, shopID, maybe[n].URL, maybe[n].Variant) != nil {
			continue
		}
		if err := pr.insert(tx, &maybe[n]); err != nil {
			return err
		}
		have = append(have, maybe[n])
	}
	return nil
}

func find(offers []store.Offer, shopID, url, variant string) *store.Offer {
	for n := range offers {
		if o := &offers[n]; url != "" && o.ShopID == shopID && o.URL == url && o.Variant == variant {
			return o
		}
	}
	return nil
}

func (p pricer) insert(tx *store.Tx, o *store.Offer) (err error) {
	if o.ID, err = tx.InsertOffer(*o); err != nil {
		return err
	}
	return p.record(tx, *o)
}

// judge compares i again with the offers that the app found itself and Marc has not
// answered. Accepted offers can teach i a new code, which can settle others, so it
// repeats until nothing changes. It stores i.
func (a *App) judge(tx *store.Tx, i *store.Item) (learned bool, err error) {
	for {
		offers, err := tx.OffersOf(i.ID)
		if err != nil {
			return false, err
		}
		again := false
		for _, o := range offers {
			open, err := openQuestion(tx, o)
			if err != nil {
				return false, err
			}
			if open {
				if o.State, o.MatchReason, err = rejudge(tx, *i, o); err != nil {
					return false, err
				}
			}
			if o.State == store.Accepted && learn(i, o) {
				again, learned = true, true
				break
			}
		}
		if !again {
			return learned, tx.UpdateItem(*i)
		}
	}
}

// rejudge stores the new verdict on o. An offer that is another product is removed, and
// returned as rejected.
func rejudge(tx *store.Tx, i store.Item, o store.Offer) (state, reason string, err error) {
	r := match.Compare(query(i), asProduct(o))
	switch r.Verdict {
	case match.Different:
		return store.Rejected, r.Reason, tx.DeleteOffer(o.ID)
	case match.Same:
		state = store.Accepted
	default:
		state = store.Suggested
	}
	if state == o.State && r.Reason == o.MatchReason {
		return state, r.Reason, nil
	}
	o.State, o.MatchReason = state, r.Reason
	return state, r.Reason, tx.UpdateOffer(o)
}
