package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Marcowich0/Shopcom/internal/plan"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// Purchase is an order that was placed.
type Purchase struct {
	ID          int64          `json:"id"`
	ShopID      string         `json:"shopId"`
	ShopName    string         `json:"shopName"`
	At          time.Time      `json:"at"`
	Lines       []PurchaseLine `json:"lines"`
	ItemsDKK    int64          `json:"itemsDkk"`
	ShippingDKK int64          `json:"shippingDkk"`
	TotalDKK    int64          `json:"totalDkk"`
	CanUndo     bool           `json:"canUndo"`
}

// PurchaseLine is an item as it was when it was bought.
type PurchaseLine struct {
	Name     string  `json:"name"`
	ImageURL *string `json:"imageUrl"`
	URL      *string `json:"url"`
	Quantity int64   `json:"quantity"`
	UnitDKK  int64   `json:"unitDkk"`
	TotalDKK int64   `json:"totalDkk"`
}

// Order names what was bought at one shop.
type Order struct {
	ShopID string
	Group  shop.Group
	Lines  []OrderLine
}

// OrderLine is an item and the offer it was bought at.
type OrderLine struct{ ItemID, OfferID int64 }

func showPurchase(p store.Purchase, failed map[int64]bool) Purchase {
	out := Purchase{ID: p.ID, ShopID: p.ShopID, ShopName: p.ShopName, At: p.At, Lines: []PurchaseLine{}, ShippingDKK: p.Shipping, CanUndo: true}
	for _, l := range p.Lines {
		total := l.UnitPrice * l.Quantity
		out.ItemsDKK += total
		out.Lines = append(out.Lines, PurchaseLine{l.Name, imageURL(l.ImageID, failed), text(l.URL), l.Quantity, l.UnitPrice, total})
	}
	out.TotalDKK = out.ItemsDKK + out.ShippingDKK
	return out
}

// Purchases returns the history, newest first.
func (a *App) Purchases(ctx context.Context) ([]Purchase, error) {
	out := []Purchase{}
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		failed, err := tx.FailedImages()
		if err != nil {
			return err
		}
		ps, err := tx.Purchases()
		for _, p := range ps {
			out = append(out, showPurchase(p, failed))
		}
		return err
	})
	return out, err
}

// Buy moves the items of one order from the list to the history, at the prices known
// now. Repeating it, as a double click does, changes nothing and returns the same
// purchase.
func (a *App) Buy(ctx context.Context, order Order) (Purchase, error) {
	if len(order.Lines) == 0 {
		return Purchase{}, invalid("The order is empty.")
	}
	seen := map[int64]bool{}
	for _, l := range order.Lines {
		if seen[l.ItemID] {
			return Purchase{}, invalid("An item is in the order twice.")
		}
		seen[l.ItemID] = true
	}
	var out Purchase
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		failed, err := tx.FailedImages()
		if err != nil {
			return err
		}
		p, err := a.purchase(tx, order)
		if errors.Is(err, store.ErrNotFound) {
			var repeated bool
			if p, repeated, err = earlier(tx, order); err == nil && !repeated {
				err = &Error{CodeConflict, "The list has changed. Look at the plan again."}
			}
		} else if err == nil {
			p.ID, err = tx.AddPurchase(p)
		}
		out = showPurchase(p, failed)
		return err
	})
	return out, err
}

// purchase makes the record of an order. It returns store.ErrNotFound if an item or
// offer is not on the list.
func (a *App) purchase(tx *store.Tx, order Order) (store.Purchase, error) {
	s, err := tx.Shop(order.ShopID)
	if err != nil {
		return store.Purchase{}, missing("The shop", err)
	}
	l := &listed{pricer: a.pricer()}
	p := store.Purchase{ShopID: s.ID, ShopName: s.Name, At: l.now}
	in := plan.Input{Rules: a.rules(l.pricer, []store.Shop{s})}
	for _, ln := range order.Lines {
		i, err := tx.ActiveItem(ln.ItemID)
		if err != nil {
			return p, err
		}
		o, err := tx.ActiveOffer(ln.OfferID)
		if err != nil {
			return p, err
		}
		if o.ItemID != i.ID || o.ShopID != s.ID || i.Group != order.Group || o.State != store.Accepted || i.NeedsChoice {
			return p, &Error{CodeConflict, "The list has changed. Look at the plan again."}
		}
		po := l.planOffer(o)
		if po.UnitPrice == nil {
			return p, &Error{CodeConflict, i.Name + " has no price. Type the price you paid first."}
		}
		po.Stock = shop.StockUnknown // it was bought, whatever the page said
		in.Items = append(in.Items, plan.Item{ID: id(i.ID), Quantity: i.Quantity, Priority: plan.Now, Group: i.Group, Offers: []plan.Offer{po}})
		p.Lines = append(p.Lines, store.PurchaseLine{
			ItemID: i.ID, OfferID: o.ID, Name: i.Name, ImageID: i.ImageID, URL: o.URL, Quantity: i.Quantity, UnitPrice: *po.UnitPrice,
		})
	}
	// With one shop to choose from, the plan is that order, with its shipping.
	res, err := plan.Compute(context.Background(), in)
	if err != nil {
		return p, planError(err)
	}
	p.Shipping = res.Compare.ShippingTotal + res.BambuLab.ShippingTotal + res.AliExpress.ShippingTotal
	return p, nil
}

// earlier returns the purchase that is exactly this order.
func earlier(tx *store.Tx, order Order) (p store.Purchase, ok bool, err error) {
	p, err = tx.PurchaseWith(order.Lines[0].ItemID)
	if errors.Is(err, store.ErrNotFound) {
		return p, false, nil
	}
	if err != nil || p.ShopID != order.ShopID || len(p.Lines) != len(order.Lines) {
		return p, false, err
	}
	for _, l := range p.Lines {
		if !slices.Contains(order.Lines, OrderLine{l.ItemID, l.OfferID}) {
			return p, false, nil
		}
	}
	return p, true, nil
}

// UndoPurchase puts the items of a purchase back on the list as they were.
func (a *App) UndoPurchase(ctx context.Context, id int64) error {
	var items []int64
	err := a.Store.Update(ctx, func(tx *store.Tx) (err error) {
		items, err = tx.UndoPurchase(id)
		return err
	})
	if err != nil {
		return missing("The purchase", err)
	}
	for _, i := range items {
		if err := a.startSearches(ctx, i); err != nil {
			return err
		}
	}
	return nil
}
