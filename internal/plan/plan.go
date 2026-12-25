// Package plan works out where to buy the items on the list for the lowest total,
// shipping included. It is pure: no I/O, no clock, no shared state.
//
// All amounts are DKK øre including VAT.
package plan

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"strings"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// DefaultShipping is used for an order when neither a rule nor a product page
// says what shipping costs.
const DefaultShipping int64 = 5000

var (
	// ErrInvalid means the input breaks a rule, such as a negative price.
	ErrInvalid = errors.New("invalid plan input")
	// ErrTooLarge means the amounts are too big to add up safely.
	ErrTooLarge = errors.New("plan amounts are too large")
)

// Priority says whether an item is bought now or later.
type Priority string

const (
	Now   Priority = "now"
	Later Priority = "later"
)

// Input is everything a plan depends on.
type Input struct {
	Items []Item
	// Rules holds the shipping rule per shop ID. Shops without one are left out.
	Rules map[string]Rule
}

// Item is one thing to buy. All units are bought in the same order.
type Item struct {
	ID       string
	Quantity int64
	Priority Priority
	Group    shop.Group
	Offers   []Offer
}

// Offer is one place to buy an item. An item may have several at the same shop.
type Offer struct {
	ID     string
	ShopID string
	// UnitPrice is nil when no price is known yet.
	UnitPrice *int64
	// Stock may be empty, which means unknown.
	Stock shop.Stock
	// Shipping is the home delivery fee stated on the product page, or nil.
	Shipping *int64
	// PriceEstimate marks a price that is too old to be trusted.
	PriceEstimate bool
}

// Rule is a shop's shipping rule.
type Rule struct {
	Fee int64
	// FreeFrom is the subtotal from which shipping is free, or nil for never.
	FreeFrom *int64
	// Estimate marks a rule that is not confirmed.
	Estimate bool
}

// Result is the answer to an Input.
type Result struct {
	// The three groups are planned separately, each with its own total.
	Compare    GroupPlan
	BambuLab   GroupPlan
	AliExpress GroupPlan

	// Comparisons shows what other ways of buying the Compare items would cost,
	// cheapest first. Only plans that cost more than Compare are included.
	Comparisons []Comparison
	// Tips are Later items worth buying now, biggest saving first.
	Tips []Tip
	// Complete is false when time ran out before every comparison and tip was
	// worked out. Those present are still right.
	Complete bool
}

// GroupPlan is the cheapest way to buy the Now items of one group.
type GroupPlan struct {
	Orders        []Order // sorted by shop ID
	ItemsTotal    int64
	ShippingTotal int64
	Total         int64
	// Estimate is set when any price or shipping in the plan is an estimate.
	Estimate bool
	// Unavailable lists the items that no shop can supply, in input order.
	Unavailable []Unavailable
	// Proven is true when no cheaper plan exists. It is false only when time ran
	// out; the plan is then the best one found so far.
	Proven bool
}

// ShippingSource says where a shipping amount comes from.
type ShippingSource string

const (
	ShippingFromRule    ShippingSource = "rule"
	ShippingFromPage    ShippingSource = "page"
	ShippingFromDefault ShippingSource = "default"
)

// Order is everything bought at one shop.
type Order struct {
	ShopID         string
	Lines          []Line // in input order
	Subtotal       int64
	Shipping       int64
	ShippingSource ShippingSource
	// ShippingEstimate is set for the default amount, for a rule that is not
	// confirmed, and for a page amount when some of the products in the order do not
	// state theirs or were read too long ago.
	ShippingEstimate bool
	// ToFreeShipping is what is missing to get free shipping, 0 when it is
	// reached or shipping is free anyway, and nil when the shop has no limit.
	ToFreeShipping *int64
}

// Total is the subtotal plus shipping.
func (o Order) Total() int64 { return o.Subtotal + o.Shipping }

// Line is one item in an order.
type Line struct {
	ItemID        string
	OfferID       string
	Quantity      int64
	UnitPrice     int64
	Total         int64
	StockUnknown  bool
	PriceEstimate bool
}

// Reason says why an item is not in the plan.
type Reason string

const (
	// OutOfStock means every known offer is out of stock.
	OutOfStock Reason = "out_of_stock"
	// NoPrice means there is no offer, or a price is missing on those that are
	// not out of stock.
	NoPrice Reason = "no_price"
)

// Unavailable is an item no shop can supply.
type Unavailable struct {
	ItemID string
	Reason Reason
}

// ComparisonKind names another way of buying the same items.
type ComparisonKind string

const (
	// CheapestEach picks the lowest price for each item and ignores shipping. Where
	// several shops have that price, it uses the ones that make the total lowest.
	CheapestEach ComparisonKind = "cheapest_each"
	// OneShop buys everything at one shop.
	OneShop ComparisonKind = "one_shop"
)

// Comparison is what another way of buying the same items costs.
type Comparison struct {
	Kind     ComparisonKind
	ShopID   string // for OneShop
	Total    int64
	Orders   int
	Saving   int64 // what the plan saves compared with this
	Estimate bool
}

// Tip is a Later item that is cheaper to buy now, together with the plan. The cheapest
// way to add it may buy some of the Now items somewhere else than in the plan, and
// the amounts take that into account.
type Tip struct {
	ItemID  string
	OfferID string
	ShopID  string
	// Marginal is how much the cheapest total rises when the item is added now.
	Marginal int64
	// Alone is the lowest cost of ordering the item by itself later.
	Alone int64
	// Saving is Alone minus Marginal.
	Saving   int64
	Estimate bool
}

// Compute returns the cheapest plan for in. If ctx ends first, it returns the best
// plan found with Proven set to false. The error is non-nil only for bad input.
//
// Each group's plan depends on nothing but the Now items of that group, the offers
// that can be used for them, and the rules of those shops.
//
// Among plans with the same total, the one with the fewest orders wins, then the
// one with the fewest unknown stock levels and estimated prices. Any remaining tie
// is broken the same way every time, whatever the order of the input.
func Compute(ctx context.Context, in Input) (Result, error) {
	now, later, unavailable, err := prepare(in)
	if err != nil {
		return Result{}, err
	}
	pl := planner{ctx: ctx, rules: in.Rules}
	scales := map[shop.Group]scale{}
	for g, items := range now {
		if scales[g], err = newScale(items, in.Rules); err != nil {
			return Result{}, err
		}
	}

	res := Result{Complete: true}
	for _, g := range []struct {
		group shop.Group
		plan  *GroupPlan
	}{
		{shop.GroupBambuLab, &res.BambuLab},
		{shop.GroupAliExpress, &res.AliExpress},
	} {
		sol := pl.solve(now[g.group], scales[g.group], nil, noCutoff, nil)
		*g.plan = pl.groupPlan(now[g.group], sol)
		g.plan.Unavailable = unavailable[g.group]
	}

	items, sc := now[shop.GroupCompare], scales[shop.GroupCompare]
	others, complete := pl.oneShop(items, sc)
	starts := make([][]int, len(others))
	for i, a := range others {
		starts[i] = a.choice
	}
	best := pl.solve(items, sc, starts, noCutoff, nil)
	res.Compare = pl.groupPlan(items, best)
	res.Compare.Unavailable = unavailable[shop.GroupCompare]
	res.Complete = complete
	each, complete := pl.cheapestEach(items, sc, best)
	res.Complete = res.Complete && complete
	res.Comparisons = pl.comparisons(items, append(each, others...), res.Compare.Total)

	tips, complete := pl.tips(items, later, best, sc, res.Compare)
	res.Tips = tips
	res.Complete = res.Complete && complete
	return res, nil
}

// entry is an item with its usable offers, in a fixed order.
type entry struct {
	item   *Item
	pos    int // position in the input
	offers []*Offer
}

func (e *entry) line(o int) int64 { return *e.offers[o].UnitPrice * e.item.Quantity }

// prepare checks in and splits it. Later holds only Compare items; Later items in
// the other groups play no part. The entries are sorted by item ID, and their
// offers by shop and offer ID, so that input order cannot influence the plan.
func prepare(in Input) (now map[shop.Group][]entry, later []entry, un map[shop.Group][]Unavailable, err error) {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
	}
	for id, r := range in.Rules {
		if r.Fee < 0 || (r.FreeFrom != nil && *r.FreeFrom < 0) {
			return nil, nil, nil, bad("shop %q has a negative shipping rule", id)
		}
	}
	now = map[shop.Group][]entry{}
	un = map[shop.Group][]Unavailable{}
	seen := make(map[string]bool, len(in.Items))
	for pos := range in.Items {
		it := &in.Items[pos]
		switch {
		case it.ID == "":
			return nil, nil, nil, bad("item %d has no ID", pos)
		case seen[it.ID]:
			return nil, nil, nil, bad("item %q is listed twice", it.ID)
		case it.Quantity <= 0:
			return nil, nil, nil, bad("item %q has quantity %d", it.ID, it.Quantity)
		case it.Priority != Now && it.Priority != Later:
			return nil, nil, nil, bad("item %q has priority %q", it.ID, it.Priority)
		case it.Group != shop.GroupCompare && it.Group != shop.GroupBambuLab && it.Group != shop.GroupAliExpress:
			return nil, nil, nil, bad("item %q has group %q", it.ID, it.Group)
		}
		seen[it.ID] = true

		e := entry{item: it, pos: pos}
		reason := OutOfStock
		if len(it.Offers) == 0 {
			reason = NoPrice
		}
		ids := make(map[string]bool, len(it.Offers))
		for i := range it.Offers {
			o := &it.Offers[i]
			switch {
			case o.ID == "" || o.ShopID == "":
				return nil, nil, nil, bad("item %q has an offer without an ID or shop", it.ID)
			case ids[o.ID]:
				return nil, nil, nil, bad("item %q has offer %q twice", it.ID, o.ID)
			case o.UnitPrice != nil && *o.UnitPrice < 0:
				return nil, nil, nil, bad("offer %q has a negative price", o.ID)
			case o.Shipping != nil && *o.Shipping < 0:
				return nil, nil, nil, bad("offer %q has negative shipping", o.ID)
			}
			ids[o.ID] = true
			switch o.Stock {
			case shop.StockOut:
				continue
			case shop.StockIn, shop.StockUnknown, "":
			default:
				return nil, nil, nil, bad("offer %q has stock %q", o.ID, o.Stock)
			}
			if o.UnitPrice == nil {
				reason = NoPrice
				continue
			}
			e.offers = append(e.offers, o)
		}
		slices.SortFunc(e.offers, func(a, b *Offer) int {
			if c := strings.Compare(a.ShopID, b.ShopID); c != 0 {
				return c
			}
			return strings.Compare(a.ID, b.ID)
		})
		switch {
		case it.Priority == Later:
			if it.Group == shop.GroupCompare && len(e.offers) > 0 {
				later = append(later, e)
			}
		case len(e.offers) == 0:
			un[it.Group] = append(un[it.Group], Unavailable{ItemID: it.ID, Reason: reason})
		default:
			now[it.Group] = append(now[it.Group], e)
		}
	}
	byID := func(a, b entry) int { return strings.Compare(a.item.ID, b.item.ID) }
	for _, es := range now {
		slices.SortFunc(es, byID)
	}
	slices.SortFunc(later, byID)
	return now, later, un, nil
}

// scale packs a plan's total, its number of orders and its number of uncertain
// choices into one integer, so that comparing two integers compares the plans in
// that order: total*unit + orders*order + uncertain.
type scale struct{ unit, order int64 }

const (
	// maxScaled leaves room to add a few packed values without overflow.
	maxScaled = math.MaxInt64 / 8
	// maxAmount keeps every sum of amounts exact as a float64.
	maxAmount = 1 << 50
)

// newScale picks weights that keep the three parts apart, and checks that no
// possible plan for items can overflow. The weights influence which of several equally
// good plans is found, so they must not depend on anything else.
func newScale(items []entry, rules map[string]Rule) (scale, error) {
	shops := map[string]int64{} // highest possible shipping
	var sum uint64
	overflow := false
	add := func(v uint64) {
		var carry uint64
		sum, carry = bits.Add64(sum, v, 0)
		overflow = overflow || carry != 0
	}
	for i := range items {
		e := &items[i]
		var most uint64
		for _, o := range e.offers {
			if r, ok := rules[o.ShopID]; ok {
				shops[o.ShopID] = r.Fee
			} else {
				fee := DefaultShipping
				if o.Shipping != nil {
					fee = max(fee, *o.Shipping)
				}
				shops[o.ShopID] = max(shops[o.ShopID], fee)
			}
			hi, lo := bits.Mul64(uint64(*o.UnitPrice), uint64(e.item.Quantity))
			overflow = overflow || hi != 0
			most = max(most, lo)
		}
		add(most)
	}
	for _, fee := range shops {
		add(uint64(fee))
	}
	// At most two uncertain things per item, and one order per item or shop.
	order := 2*int64(len(items)) + 1
	unit := order * int64(min(len(items), len(shops))+1)
	hi, lo := bits.Mul64(sum, uint64(unit))
	if overflow || sum > maxAmount || hi != 0 || lo > maxScaled {
		return scale{}, ErrTooLarge
	}
	return scale{unit: unit, order: order}, nil
}

// planner holds what every step of one Compute call shares.
type planner struct {
	ctx   context.Context
	rules map[string]Rule
}

// orders builds the orders for a choice of one offer per entry.
func (pl *planner) orders(items []entry, choice []int) []Order {
	byShop := map[string][]int{}
	for i, c := range choice {
		id := items[i].offers[c].ShopID
		byShop[id] = append(byShop[id], i)
	}
	out := make([]Order, 0, len(byShop))
	for id, idx := range byShop {
		slices.SortFunc(idx, func(a, b int) int { return items[a].pos - items[b].pos })
		o := Order{ShopID: id, Lines: make([]Line, 0, len(idx))}
		var highest *int64
		unsure := false // some product does not state its shipping, or did so long ago
		for _, i := range idx {
			e := &items[i]
			of := e.offers[choice[i]]
			o.Lines = append(o.Lines, Line{
				ItemID: e.item.ID, OfferID: of.ID, Quantity: e.item.Quantity,
				UnitPrice: *of.UnitPrice, Total: e.line(choice[i]),
				StockUnknown: of.Stock != shop.StockIn, PriceEstimate: of.PriceEstimate,
			})
			o.Subtotal += e.line(choice[i])
			unsure = unsure || of.Shipping == nil || of.PriceEstimate
			if of.Shipping != nil && (highest == nil || *of.Shipping > *highest) {
				highest = of.Shipping
			}
		}
		rule, hasRule := pl.rules[id]
		switch {
		case hasRule:
			o.Shipping, o.ShippingSource, o.ShippingEstimate = rule.Fee, ShippingFromRule, rule.Estimate
			if rule.FreeFrom != nil {
				left := max(0, *rule.FreeFrom-o.Subtotal)
				if left == 0 || rule.Fee == 0 {
					left, o.Shipping = 0, 0
				}
				o.ToFreeShipping = &left
			}
		case highest != nil:
			o.Shipping, o.ShippingSource, o.ShippingEstimate = *highest, ShippingFromPage, unsure
		default:
			o.Shipping, o.ShippingSource, o.ShippingEstimate = DefaultShipping, ShippingFromDefault, true
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b Order) int { return strings.Compare(a.ShopID, b.ShopID) })
	return out
}

func (pl *planner) groupPlan(items []entry, sol solution) GroupPlan {
	g := GroupPlan{Orders: pl.orders(items, sol.choice), Proven: sol.proven}
	for _, o := range g.Orders {
		g.ItemsTotal += o.Subtotal
		g.ShippingTotal += o.Shipping
		g.Estimate = g.Estimate || o.ShippingEstimate
		for _, l := range o.Lines {
			g.Estimate = g.Estimate || l.PriceEstimate
		}
	}
	g.Total = g.ItemsTotal + g.ShippingTotal
	return g
}

// alternative is another way of buying the same items.
type alternative struct {
	kind   ComparisonKind
	shopID string
	choice []int
}

// oneShop returns the cheapest plan at each shop that has all the items. It also
// reports whether there was time for all of them.
func (pl *planner) oneShop(items []entry, sc scale) (out []alternative, complete bool) {
	supplies := map[string]int{} // how many of the items each shop has
	for _, e := range items {
		seen := map[string]bool{}
		for _, o := range e.offers {
			if !seen[o.ShopID] {
				seen[o.ShopID] = true
				supplies[o.ShopID]++
			}
		}
	}
	var ids []string
	for id, n := range supplies {
		if n == len(items) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	complete = true
	for _, id := range ids {
		// Even within one shop there can be a choice between several offers.
		choice := pl.solveWith(items, sc, func(_ *entry, o *Offer) bool { return o.ShopID == id })
		if choice == nil {
			complete = false
			continue
		}
		out = append(out, alternative{kind: OneShop, shopID: id, choice: choice})
	}
	return out, complete
}

// cheapestEach returns the cheapest plan that buys every item at its lowest price, or
// none if that is no dearer than best. It also reports whether there was time for it.
func (pl *planner) cheapestEach(items []entry, sc scale, best solution) ([]alternative, bool) {
	if !best.proven {
		return nil, false
	}
	same := true // best buys every item at its lowest price already
	lowest := make(map[*entry]int64, len(items))
	for i := range items {
		e := &items[i]
		least := *e.offers[0].UnitPrice
		for _, o := range e.offers {
			least = min(least, *o.UnitPrice)
		}
		lowest[e] = least
		same = same && *e.offers[best.choice[i]].UnitPrice == least
	}
	if same {
		return nil, true
	}
	choice := pl.solveWith(items, sc, func(e *entry, o *Offer) bool { return *o.UnitPrice == lowest[e] })
	if choice == nil {
		return nil, false
	}
	return []alternative{{kind: CheapestEach, choice: choice}}, true
}

// solveWith finds the cheapest choice among the offers that keep accepts, of which
// every item must have one. It returns nil if time ran out: the total could then be
// too high, and so the saving compared with it.
func (pl *planner) solveWith(items []entry, sc scale, keep func(*entry, *Offer) bool) []int {
	some := make([]entry, len(items))
	from := make([][]int, len(items)) // where the kept offers were
	for i := range items {
		some[i] = entry{item: items[i].item, pos: items[i].pos}
		for j, o := range items[i].offers {
			if keep(&items[i], o) {
				some[i].offers = append(some[i].offers, o)
				from[i] = append(from[i], j)
			}
		}
	}
	sol := pl.solve(some, sc, nil, noCutoff, nil)
	if !sol.proven {
		return nil
	}
	for i, o := range sol.choice {
		sol.choice[i] = from[i][o]
	}
	return sol.choice
}

func (pl *planner) comparisons(items []entry, alts []alternative, total int64) []Comparison {
	var out []Comparison
	for _, a := range alts {
		g := pl.groupPlan(items, solution{choice: a.choice})
		if g.Total <= total {
			continue
		}
		out = append(out, Comparison{
			Kind: a.kind, ShopID: a.shopID, Total: g.Total, Orders: len(g.Orders),
			Saving: g.Total - total, Estimate: g.Estimate,
		})
	}
	slices.SortStableFunc(out, func(a, b Comparison) int {
		if a.Total != b.Total {
			if a.Total < b.Total {
				return -1
			}
			return 1
		}
		return a.Orders - b.Orders
	})
	return out
}

// tips finds the Later items that are cheaper to add to the plan now than to
// order alone later. It also reports whether there was time for all of them.
func (pl *planner) tips(items, later []entry, base solution, sc scale, plan GroupPlan) ([]Tip, bool) {
	if len(items) == 0 || len(later) == 0 {
		return nil, true
	}
	if !base.proven {
		return nil, false
	}
	var out []Tip
	complete := true
	for _, e := range later {
		with := append(slices.Clone(items), e)
		wider, err := newScale(with, pl.rules)
		if err != nil {
			continue // only an absurd price can do this, and the plan is still right
		}
		// The cheapest order for the item alone.
		alone := GroupPlan{Total: math.MaxInt64}
		bestOffer := 0
		for o := range e.offers {
			g := pl.groupPlan([]entry{e}, solution{choice: []int{o}})
			if g.Total < alone.Total {
				alone, bestOffer = g, o
			}
		}
		start := append(slices.Clone(base.choice), bestOffer)
		prices := append(slices.Clone(base.prices), float64(alone.Total*sc.unit))
		for i := range prices {
			prices[i] *= float64(wider.unit) / float64(sc.unit)
		}
		// Only plans that save something matter, so stop looking for others.
		cutoff := (plan.Total + alone.Total) * wider.unit
		sol := pl.solve(with, wider, [][]int{start}, cutoff, prices)
		if !sol.proven {
			complete = false
			continue
		}
		if sol.choice == nil {
			continue
		}
		g := pl.groupPlan(with, sol)
		chosen := e.offers[sol.choice[len(items)]]
		marginal := g.Total - plan.Total
		out = append(out, Tip{
			ItemID: e.item.ID, OfferID: chosen.ID, ShopID: chosen.ShopID,
			Marginal: marginal, Alone: alone.Total, Saving: alone.Total - marginal,
			Estimate: g.Estimate || plan.Estimate || alone.Estimate,
		})
	}
	slices.SortStableFunc(out, func(a, b Tip) int {
		if a.Saving != b.Saving {
			if a.Saving > b.Saving {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ItemID, b.ItemID)
	})
	return out, complete
}

// uncertain counts what is not known for sure about o, for breaking ties.
func uncertain(o *Offer) int64 {
	var n int64
	if o.Stock != shop.StockIn {
		n++
	}
	if o.PriceEstimate {
		n++
	}
	return n
}
