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
	Buyer       string         `json:"buyer"`
	At          time.Time      `json:"at"`
	Lines       []PurchaseLine `json:"lines"`
	ItemsDKK    int64          `json:"itemsDkk"`
	ShippingDKK int64          `json:"shippingDkk"`
	TotalDKK    int64          `json:"totalDkk"`
	CanUndo     bool           `json:"canUndo"`
}

// PurchaseLine is an item as it was when it was bought.
type PurchaseLine struct {
	ItemID   int64       `json:"itemId"`
	Project  *ProjectRef `json:"project"`
	Name     string      `json:"name"`
	Variant  *string     `json:"variant"`
	ImageURL *string     `json:"imageUrl"`
	URL      *string     `json:"url"`
	Quantity int64       `json:"quantity"`
	UnitDKK  int64       `json:"unitDkk"`
	TotalDKK int64       `json:"totalDkk"`
}

// Order is what was bought at one shop, as the plan showed it to Marc.
type Order struct {
	ShopID      string
	Buyer       string
	Group       shop.Group
	Lines       []OrderLine
	ShippingDKK int64
}

// OrderLine is an item and the offer it was bought at.
type OrderLine struct{ ItemID, OfferID, Quantity, UnitDKK int64 }

// check finds what is wrong with an order whatever is on the list.
func (o Order) check() error {
	if len(o.Lines) == 0 {
		return invalid("The order is empty.")
	}
	seen := map[int64]bool{}
	for _, l := range o.Lines {
		if seen[l.ItemID] {
			return invalid("An item is in the order twice.")
		}
		seen[l.ItemID] = true
	}
	return nil
}

// errOtherPlan means that the plan is no longer the one that Marc saw.
var errOtherPlan = &Error{CodeConflict, "The plan has changed. Look at it again before you confirm."}

func showPurchase(p store.Purchase, failed map[int64]bool, projects map[int64]*ProjectRef) Purchase {
	out := Purchase{ID: p.ID, ShopID: p.ShopID, ShopName: p.ShopName, Buyer: p.Buyer, At: p.At, Lines: []PurchaseLine{}, ShippingDKK: p.Shipping, CanUndo: true}
	for _, l := range p.Lines {
		total := l.UnitPrice * l.Quantity
		out.ItemsDKK += total
		out.Lines = append(out.Lines, PurchaseLine{l.ItemID, projects[l.ProjectID], l.Name, text(l.Variant), imageURL(l.ImageID, failed), text(l.URL), l.Quantity, l.UnitPrice, total})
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
		projects, err := projectRefs(tx)
		if err != nil {
			return err
		}
		ps, err := tx.Purchases()
		for _, p := range ps {
			out = append(out, showPurchase(p, failed, projects))
		}
		return err
	})
	return out, err
}

// Buy moves the items of one order from the list to the history. If a price, a quantity
// or the shipping is no longer what the order says, nothing changes and the error has
// CodeConflict. Repeating it, as a double click does, returns the same purchase.
func (a *App) Buy(ctx context.Context, order Order) (Purchase, error) {
	if err := order.check(); err != nil {
		return Purchase{}, err
	}
	var out Purchase
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		p, _, err := a.purchase(tx, order)
		if errors.Is(err, store.ErrNotFound) {
			var repeated bool
			if p, repeated, err = earlier(tx, order); err == nil && !repeated {
				err = errOtherPlan
			}
		} else if err == nil {
			p.ID, err = tx.AddPurchase(p)
		}
		if err == nil {
			out, err = purchaseShown(tx, p.ID)
		}
		return err
	})
	return out, err
}

func purchaseShown(tx *store.Tx, id int64) (Purchase, error) {
	p, err := tx.Purchase(id)
	if err != nil {
		return Purchase{}, err
	}
	failed, err := tx.FailedImages()
	if err != nil {
		return Purchase{}, err
	}
	projects, err := projectRefs(tx)
	return showPurchase(p, failed, projects), err
}

// PurchaseChange corrects how a purchase is filed. Nil fields stay as they are.
type PurchaseChange struct {
	Buyer    *string
	Projects map[int64]int64 // the project of each item in it that changes, 0 for none
}

// ChangePurchase files a purchase under another buyer, or its items under other projects.
func (a *App) ChangePurchase(ctx context.Context, id int64, c PurchaseChange) (Purchase, error) {
	var out Purchase
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		if c.Buyer != nil {
			b, err := buyer(*c.Buyer)
			if err != nil {
				return err
			}
			if err := tx.SetPurchaseBuyer(id, b); err != nil {
				return err
			}
		}
		for item, project := range c.Projects {
			if err := checkProject(tx, project); err != nil {
				return err
			}
			if err := tx.SetPurchaseProject(id, item, project); err != nil {
				return err
			}
		}
		var err error
		out, err = purchaseShown(tx, id)
		return err
	})
	return out, missing("The purchase", err)
}

// estimates says which amounts of an order are not certain.
type estimates struct {
	lines    []bool
	shipping bool
}

// purchase makes the record of an order, and checks it against what the plan is now. It
// returns store.ErrNotFound if an item or offer is not on the list.
func (a *App) purchase(tx *store.Tx, order Order) (store.Purchase, estimates, error) {
	var unsure estimates
	s, err := tx.Shop(order.ShopID)
	if err != nil {
		return store.Purchase{}, unsure, missing("The shop", err)
	}
	l, err := a.load(tx)
	if err != nil {
		return store.Purchase{}, unsure, err
	}
	p := store.Purchase{ShopID: s.ID, ShopName: s.Name, At: l.now}
	unsurePage := false
	in := plan.Input{Rules: a.rules(l.of(order.Buyer), []store.Shop{s})}
	for _, ln := range order.Lines {
		i, err := tx.ActiveItem(ln.ItemID)
		if err != nil {
			return p, unsure, err
		}
		o, err := tx.ActiveOffer(ln.OfferID)
		if err != nil {
			return p, unsure, err
		}
		if o.ItemID != i.ID || o.ShopID != s.ID || i.Group != order.Group || i.Buyer != order.Buyer || o.State != store.Accepted || i.NeedsChoice {
			return p, unsure, errOtherPlan
		}
		po := l.planOffer(o)
		if po.UnitPrice == nil || *po.UnitPrice != ln.UnitDKK || i.Quantity != ln.Quantity {
			return p, unsure, errOtherPlan
		}
		unsure.lines = append(unsure.lines, po.PriceEstimate)
		unsurePage = unsurePage || unsureShipping(o)
		po.Stock = shop.StockUnknown // it was bought, whatever the page said
		in.Items = append(in.Items, plan.Item{ID: id(i.ID), Quantity: i.Quantity, Priority: plan.Now, Group: i.Group, Offers: []plan.Offer{po}})
		p.Lines = append(p.Lines, store.PurchaseLine{
			ItemID: i.ID, OfferID: o.ID, Name: i.Name, Variant: i.Variant, ImageID: i.ImageID, URL: o.URL, Quantity: i.Quantity, UnitPrice: *po.UnitPrice,
		})
	}
	// With one shop to choose from, the plan is that order, with its shipping.
	res, err := plan.Compute(context.Background(), in)
	if err != nil {
		return p, unsure, planError(err)
	}
	p.Shipping = res.Compare.ShippingTotal + res.BambuLab.ShippingTotal + res.AliExpress.ShippingTotal
	for _, o := range slices.Concat(res.Compare.Orders, res.BambuLab.Orders, res.AliExpress.Orders) {
		unsure.shipping = unsure.shipping || o.ShippingEstimate || o.ShippingSource == plan.ShippingFromPage && unsurePage
	}
	if p.Shipping != order.ShippingDKK {
		return p, unsure, errOtherPlan
	}
	return p, unsure, nil
}

// earlier returns the purchase that is exactly this order.
func earlier(tx *store.Tx, order Order) (p store.Purchase, ok bool, err error) {
	p, err = tx.PurchaseWith(order.Lines[0].ItemID)
	if errors.Is(err, store.ErrNotFound) {
		return p, false, nil
	}
	if err != nil || p.ShopID != order.ShopID || p.Buyer != order.Buyer || p.Shipping != order.ShippingDKK || len(p.Lines) != len(order.Lines) {
		return p, false, err
	}
	for _, l := range p.Lines {
		if !slices.Contains(order.Lines, OrderLine{l.ItemID, l.OfferID, l.Quantity, l.UnitPrice}) {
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
