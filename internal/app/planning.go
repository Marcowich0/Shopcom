package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/plan"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// planTime is how long Marc waits at most for a plan. If it is not enough, he gets the
// best one found, which says that it is not proven.
const planTime = 3 * time.Second

// Plan is the cheapest way to buy the items marked Buy now.
type Plan struct {
	Groups     []PlanGroup `json:"groups"`
	ComputedAt time.Time   `json:"computedAt"`
}

// PlanGroup is the plan for items that are compared with each other.
type PlanGroup struct {
	Group       shop.Group    `json:"group"`
	Orders      []PlanOrder   `json:"orders"`
	ItemsDKK    int64         `json:"itemsDkk"`
	ShippingDKK int64         `json:"shippingDkk"`
	TotalDKK    int64         `json:"totalDkk"`
	Estimate    bool          `json:"estimate"`
	Proven      bool          `json:"proven"`
	Comparisons []Comparison  `json:"comparisons"`
	Tips        []Tip         `json:"tips"`
	Unavailable []Unavailable `json:"unavailable"`
}

// PlanOrder is what to buy at one shop.
type PlanOrder struct {
	ShopID                   string              `json:"shopId"`
	ShopName                 string              `json:"shopName"`
	Lines                    []PlanLine          `json:"lines"`
	ItemsDKK                 int64               `json:"itemsDkk"`
	ShippingDKK              int64               `json:"shippingDkk"`
	TotalDKK                 int64               `json:"totalDkk"`
	ShippingSource           plan.ShippingSource `json:"shippingSource"`
	ShippingEstimate         bool                `json:"shippingEstimate"`
	Estimate                 bool                `json:"estimate"`
	FreeShippingRemainingDKK *int64              `json:"freeShippingRemainingDkk"`
}

// PlanLine is one item in an order.
type PlanLine struct {
	ItemID   int64      `json:"itemId"`
	OfferID  int64      `json:"offerId"`
	Name     string     `json:"name"`
	Variant  *string    `json:"variant"`
	ImageURL *string    `json:"imageUrl"`
	URL      string     `json:"url"`
	Quantity int64      `json:"quantity"`
	UnitDKK  int64      `json:"unitDkk"`
	TotalDKK int64      `json:"totalDkk"`
	Stock    shop.Stock `json:"stock"`
	Delivery *string    `json:"delivery"`
	Estimate bool       `json:"estimate"`
	Manual   bool       `json:"manual"`
	PriceAt  *time.Time `json:"priceAt"`
}

// Comparison is what buying the same items another way costs.
type Comparison struct {
	Kind       string  `json:"kind"`
	ShopName   *string `json:"shopName"`
	TotalDKK   int64   `json:"totalDkk"`
	OrderCount int     `json:"orderCount"`
	SavingDKK  int64   `json:"savingDkk"`
}

// Tip is a Later item that is cheaper to buy now.
type Tip struct {
	ItemID    int64   `json:"itemId"`
	Name      string  `json:"name"`
	ImageURL  *string `json:"imageUrl"`
	ShopID    string  `json:"shopId"`
	ShopName  string  `json:"shopName"`
	SavingDKK int64   `json:"savingDkk"`
	ExtraDKK  int64   `json:"extraDkk"`
}

// Unavailable is an item that cannot be bought now, and why.
type Unavailable struct {
	ItemID   int64   `json:"itemId"`
	Name     string  `json:"name"`
	ImageURL *string `json:"imageUrl"`
	Reason   string  `json:"reason"`
}

// planState keeps the last plan, since the same input always gives the same plan and a
// long list can take seconds.
type planState struct {
	mu    sync.Mutex
	input string
	last  plan.Result
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

// unid reads an ID that id made.
func unid(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// rules returns the shipping rule of each shop: Marc's, or else the shop's own. The
// latter is left out if it does not hold for something that may be bought there now;
// shipping is then what the pages say, or the default.
func (a *App) rules(l *listed, shops []store.Shop) map[string]plan.Rule {
	except := map[string]bool{}
	for _, i := range l.items {
		for _, o := range l.offers[i.ID] {
			if o.NoShippingRule && i.Priority == Now && !i.NeedsChoice && l.usable(o) {
				except[o.ShopID] = true
			}
		}
	}
	rules := map[string]plan.Rule{}
	for _, s := range shops {
		if s.Fee != nil {
			rules[s.ID] = plan.Rule{Fee: *s.Fee, FreeFrom: s.FreeFrom}
		} else if r, ok := l.stated(a.Internet.Shipping[s.ID]); ok && !except[s.ID] {
			rules[s.ID] = r
		}
	}
	return rules
}

// unsureShipping reports whether home delivery of o can cost more than its page says.
func unsureShipping(o store.Offer) bool {
	return o.ManualShipping == nil && (o.ShippingUncertain || o.NoShippingRule)
}

// stated converts a shop's own shipping rule. ok is false if there is none, or no
// exchange rate for it.
func (p pricer) stated(r shop.ShippingRule) (rule plan.Rule, ok bool) {
	if r.Fee.Currency == "" {
		return rule, false
	}
	if rule.Fee, ok = p.dkk(r.Fee, true); ok && r.FreeFrom != nil {
		var from int64
		from, ok = p.dkk(*r.FreeFrom, true)
		rule.FreeFrom = &from
	}
	rule.Estimate = r.Unconfirmed
	return rule, ok
}

func (l *listed) planOffer(o store.Offer) plan.Offer {
	p := l.unitPrice(o)
	return plan.Offer{ID: id(o.ID), ShopID: o.ShopID, UnitPrice: p.dkk, Stock: o.Stock, Shipping: l.shipping(o), PriceEstimate: p.estimate}
}

// Plan works out where to buy.
func (a *App) Plan(ctx context.Context) (Plan, error) {
	var l *listed
	var shops []store.Shop
	err := a.Store.View(ctx, func(tx *store.Tx) (err error) {
		if l, err = a.load(tx); err == nil {
			shops, err = tx.Shops()
		}
		return err
	})
	if err != nil {
		return Plan{}, err
	}
	in := plan.Input{Rules: a.rules(l, shops)}
	open := map[shop.Group][]Unavailable{} // items that need a choice first
	for _, i := range l.items {
		if i.NeedsChoice {
			if i.Priority == Now {
				open[i.Group] = append(open[i.Group], Unavailable{i.ID, i.Name, l.image(i.ImageID), statusNeedsVariant})
			}
			continue
		}
		pi := plan.Item{ID: id(i.ID), Quantity: i.Quantity, Priority: plan.Priority(i.Priority), Group: i.Group}
		for _, o := range l.offers[i.ID] {
			if o.State == store.Accepted {
				pi.Offers = append(pi.Offers, l.planOffer(o))
			}
		}
		in.Items = append(in.Items, pi)
	}
	res, err := a.compute(ctx, in)
	if err != nil {
		return Plan{}, planError(err)
	}
	return l.plan(res, open, shops), nil
}

func planError(err error) error {
	if errors.Is(err, plan.ErrTooLarge) {
		return invalid("The amounts on the list are too large to add up.")
	}
	return err
}

func (a *App) compute(ctx context.Context, in plan.Input) (plan.Result, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return plan.Result{}, err
	}
	s := &a.plans
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.input == string(b) {
		return s.last, nil
	}
	ctx, cancel := context.WithTimeout(ctx, planTime)
	defer cancel()
	res, err := plan.Compute(ctx, in)
	if err != nil {
		return res, err
	}
	if res.Complete && res.Compare.Proven && res.BambuLab.Proven && res.AliExpress.Proven {
		s.input, s.last = string(b), res
	}
	return res, nil
}

// plan shows a result.
func (l *listed) plan(res plan.Result, open map[shop.Group][]Unavailable, shops []store.Shop) Plan {
	names := map[string]string{}
	for _, s := range shops {
		names[s.ID] = s.Name
	}
	items := map[string]store.Item{}
	offers := map[string]store.Offer{}
	for _, i := range l.items {
		items[id(i.ID)] = i
		for _, o := range l.offers[i.ID] {
			offers[id(o.ID)] = o
		}
	}

	out := Plan{Groups: []PlanGroup{}, ComputedAt: l.now}
	for _, g := range []struct {
		group shop.Group
		plan  plan.GroupPlan
	}{{shop.GroupCompare, res.Compare}, {shop.GroupBambuLab, res.BambuLab}, {shop.GroupAliExpress, res.AliExpress}} {
		pg := PlanGroup{
			Group: g.group, Orders: []PlanOrder{}, ItemsDKK: g.plan.ItemsTotal, ShippingDKK: g.plan.ShippingTotal,
			TotalDKK: g.plan.Total, Estimate: g.plan.Estimate, Proven: g.plan.Proven,
			Comparisons: []Comparison{}, Tips: []Tip{}, Unavailable: []Unavailable{},
		}
		for _, o := range g.plan.Orders {
			po := PlanOrder{
				ShopID: o.ShopID, ShopName: names[o.ShopID], Lines: []PlanLine{}, ItemsDKK: o.Subtotal, ShippingDKK: o.Shipping,
				TotalDKK: o.Total(), ShippingSource: o.ShippingSource, ShippingEstimate: o.ShippingEstimate,
				Estimate: o.ShippingEstimate, FreeShippingRemainingDKK: o.ToFreeShipping,
			}
			for _, ln := range o.Lines {
				i, offer := items[ln.ItemID], offers[ln.OfferID]
				p := l.unitPrice(offer)
				po.ShippingEstimate = po.ShippingEstimate || o.ShippingSource == plan.ShippingFromPage && unsureShipping(offer)
				po.Estimate = po.Estimate || po.ShippingEstimate || ln.PriceEstimate
				po.Lines = append(po.Lines, PlanLine{
					ItemID: i.ID, OfferID: offer.ID, Name: i.Name, Variant: text(i.Variant), ImageURL: l.image(i.ImageID), URL: offer.URL,
					Quantity: ln.Quantity, UnitDKK: ln.UnitPrice, TotalDKK: ln.Total, Stock: offer.Stock,
					Delivery: text(offer.Delivery), Estimate: ln.PriceEstimate, Manual: p.manual, PriceAt: moment(p.at),
				})
			}
			pg.Estimate = pg.Estimate || po.Estimate
			pg.Orders = append(pg.Orders, po)
		}
		for _, u := range g.plan.Unavailable {
			i := items[u.ItemID]
			pg.Unavailable = append(pg.Unavailable, Unavailable{i.ID, i.Name, l.image(i.ImageID), string(u.Reason)})
		}
		pg.Unavailable = append(pg.Unavailable, open[g.group]...)
		if g.group == shop.GroupCompare {
			pg.Comparisons, pg.Tips = l.extras(res, items, names)
		} else if len(pg.Orders) == 0 && len(pg.Unavailable) == 0 {
			continue
		}
		out.Groups = append(out.Groups, pg)
	}
	return out
}

func (l *listed) extras(res plan.Result, items map[string]store.Item, names map[string]string) ([]Comparison, []Tip) {
	comparisons, tips := []Comparison{}, []Tip{}
	for _, c := range res.Comparisons {
		out := Comparison{Kind: "cheapest_per_item", TotalDKK: c.Total, OrderCount: c.Orders, SavingDKK: c.Saving}
		if c.Kind == plan.OneShop {
			out.Kind, out.ShopName = "single_shop", text(names[c.ShopID])
		}
		comparisons = append(comparisons, out)
	}
	for _, t := range res.Tips {
		i := items[t.ItemID]
		tips = append(tips, Tip{i.ID, i.Name, l.image(i.ImageID), t.ShopID, names[t.ShopID], t.Saving, t.Marginal})
	}
	return comparisons, tips
}
