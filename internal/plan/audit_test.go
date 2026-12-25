package plan_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/plan"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// This file checks everything in a Result, for all groups at once, against a second
// reading of the spec. It sees only what package plan exports. The minimum is found by
// working out the best order at each shop for every set of items, and then the best way
// to split the items into such sets. That allows for more items and offers than trying
// every choice.

// cost is a plan's total, its number of orders and its number of uncertain choices,
// compared in that order.
type cost [3]int64

var unreachable = cost{1 << 60}

func (a cost) plus(b cost) cost { return cost{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func usable(o plan.Offer) bool { return o.Stock != shop.StockOut && o.UnitPrice != nil }

func uncertain(o plan.Offer) (n int64) {
	if o.Stock != shop.StockIn {
		n++
	}
	if o.PriceEstimate {
		n++
	}
	return n
}

// shippingOf is what an order of the given offers costs to have delivered.
func shippingOf(rules map[string]plan.Rule, shopID string, subtotal int64, offers []plan.Offer) (int64, plan.ShippingSource, bool) {
	if r, ok := rules[shopID]; ok {
		if r.FreeFrom != nil && subtotal >= *r.FreeFrom {
			return 0, plan.ShippingFromRule, r.Estimate
		}
		return r.Fee, plan.ShippingFromRule, r.Estimate
	}
	highest, unsure := int64(-1), false
	for _, o := range offers {
		if o.Shipping == nil || o.PriceEstimate {
			unsure = true
		}
		if o.Shipping != nil {
			highest = max(highest, *o.Shipping)
		}
	}
	if highest < 0 {
		return 5000, plan.ShippingFromDefault, true
	}
	return highest, plan.ShippingFromPage, unsure
}

// cheapest returns the lowest cost of buying items with the offers that keep accepts.
func cheapest(items []plan.Item, rules map[string]plan.Rule, keep func(plan.Item, plan.Offer) bool) cost {
	all := 1<<len(items) - 1
	best := slices.Repeat([]cost{unreachable}, all+1)
	best[0] = cost{}
	shops := map[string]bool{}
	for _, it := range items {
		for _, o := range it.Offers {
			shops[o.ShopID] = true
		}
	}
	for id := range shops {
		order := slices.Repeat([]cost{unreachable}, all+1)
		var pick func(i, set int, subtotal, unsure int64, offers []plan.Offer)
		pick = func(i, set int, subtotal, unsure int64, offers []plan.Offer) {
			if i == len(items) {
				if set != 0 {
					fee, _, _ := shippingOf(rules, id, subtotal, offers)
					if c := (cost{subtotal + fee, 1, unsure}); slices.Compare(c[:], order[set][:]) < 0 {
						order[set] = c
					}
				}
				return
			}
			pick(i+1, set, subtotal, unsure, offers)
			for _, o := range items[i].Offers {
				if o.ShopID == id && usable(o) && keep(items[i], o) {
					pick(i+1, set|1<<i, subtotal+*o.UnitPrice*items[i].Quantity, unsure+uncertain(o), append(slices.Clip(offers), o))
				}
			}
		}
		pick(0, 0, 0, 0, nil)
		next := slices.Clone(best)
		for set := 1; set <= all; set++ {
			for here := set; here > 0; here = (here - 1) & set {
				if order[here][0] < unreachable[0] && best[set^here][0] < unreachable[0] {
					if c := order[here].plus(best[set^here]); slices.Compare(c[:], next[set][:]) < 0 {
						next[set] = c
					}
				}
			}
		}
		best = next
	}
	return best[all]
}

func anyOffer(plan.Item, plan.Offer) bool { return true }

func at(shopID string) func(plan.Item, plan.Offer) bool {
	return func(_ plan.Item, o plan.Offer) bool { return o.ShopID == shopID }
}

func lowestPrice(it plan.Item, o plan.Offer) bool {
	return !slices.ContainsFunc(it.Offers, func(x plan.Offer) bool { return usable(x) && *x.UnitPrice < *o.UnitPrice })
}

// auditGroup checks g against the usable items of its group.
func auditGroup(t *testing.T, items []plan.Item, rules map[string]plan.Rule, g plan.GroupPlan) {
	t.Helper()
	var got cost
	var itemsTotal int64
	estimate := false
	left := map[string]plan.Item{}
	for _, it := range items {
		left[it.ID] = it
	}
	for _, o := range g.Orders {
		var offers []plan.Offer
		var subtotal int64
		for _, l := range o.Lines {
			it := left[l.ItemID]
			delete(left, l.ItemID)
			i := slices.IndexFunc(it.Offers, func(x plan.Offer) bool { return x.ID == l.OfferID })
			if i < 0 || !usable(it.Offers[i]) || it.Offers[i].ShopID != o.ShopID {
				t.Fatalf("line %+v at %s cannot be bought", l, o.ShopID)
			}
			of := it.Offers[i]
			want(t, "line", l, plan.Line{ItemID: it.ID, OfferID: of.ID, Quantity: it.Quantity, UnitPrice: *of.UnitPrice,
				Total: *of.UnitPrice * it.Quantity, StockUnknown: of.Stock != shop.StockIn, PriceEstimate: of.PriceEstimate})
			offers = append(offers, of)
			subtotal += l.Total
			got[2] += uncertain(of)
			estimate = estimate || of.PriceEstimate
		}
		fee, source, unsure := shippingOf(rules, o.ShopID, subtotal, offers)
		var missing *int64
		if r := rules[o.ShopID]; r.FreeFrom != nil {
			missing = new(int64)
			if fee > 0 {
				*missing = *r.FreeFrom - subtotal
			}
		}
		want(t, "order", o, plan.Order{ShopID: o.ShopID, Lines: o.Lines, Subtotal: subtotal, Shipping: fee,
			ShippingSource: source, ShippingEstimate: unsure, ToFreeShipping: missing})
		estimate = estimate || unsure
		itemsTotal += subtotal
		got = got.plus(cost{subtotal + fee, 1, 0})
	}
	want(t, "items left out", len(left), 0)
	want(t, "items total", g.ItemsTotal, itemsTotal)
	want(t, "total", []int64{g.Total, g.ItemsTotal + g.ShippingTotal}, []int64{got[0], got[0]})
	want(t, "estimate", g.Estimate, estimate)
	want(t, "cost", got, cheapest(items, rules, anyOffer))
}

func want[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}

func audit(t *testing.T, in plan.Input, res plan.Result) {
	t.Helper()
	groups := map[shop.Group][]plan.Item{}
	missing := map[shop.Group][]plan.Unavailable{}
	var later []plan.Item
	for _, it := range in.Items {
		switch {
		case slices.ContainsFunc(it.Offers, usable):
			if it.Priority == plan.Now {
				groups[it.Group] = append(groups[it.Group], it)
			} else if it.Group == shop.GroupCompare {
				later = append(later, it)
			}
		case it.Priority == plan.Now:
			u := plan.Unavailable{ItemID: it.ID, Reason: plan.NoPrice}
			if len(it.Offers) > 0 && !slices.ContainsFunc(it.Offers, func(o plan.Offer) bool { return o.Stock != shop.StockOut }) {
				u.Reason = plan.OutOfStock
			}
			missing[it.Group] = append(missing[it.Group], u)
		}
	}
	for group, g := range map[shop.Group]plan.GroupPlan{
		shop.GroupCompare: res.Compare, shop.GroupBambuLab: res.BambuLab, shop.GroupAliExpress: res.AliExpress,
	} {
		want(t, "proven", g.Proven, true)
		want(t, "unavailable", g.Unavailable, missing[group])
		auditGroup(t, groups[group], in.Rules, g)
	}
	want(t, "complete", res.Complete, true)

	items, total := groups[shop.GroupCompare], res.Compare.Total
	others, tips := map[string][2]int64{}, map[string][2]int64{} // total and orders; marginal and alone
	if len(items) > 0 {
		add := func(name string, c cost) {
			if c != unreachable && c[0] > total {
				others[name] = [2]int64{c[0], c[1]}
			}
		}
		add(string(plan.CheapestEach), cheapest(items, in.Rules, lowestPrice))
		for _, id := range shopIDs {
			add(string(plan.OneShop)+id, cheapest(items, in.Rules, at(id)))
		}
		for _, it := range later {
			alone := cheapest([]plan.Item{it}, in.Rules, anyOffer)[0]
			extra := cheapest(append(slices.Clip(items), it), in.Rules, anyOffer)[0] - total
			if extra < alone {
				tips[it.ID] = [2]int64{extra, alone}
			}
		}
	}
	gotOthers, gotTips := map[string][2]int64{}, map[string][2]int64{}
	for _, c := range res.Comparisons {
		gotOthers[string(c.Kind)+c.ShopID] = [2]int64{c.Total, int64(c.Orders)}
		want(t, "saving", c.Saving, c.Total-total)
	}
	for _, tip := range res.Tips {
		gotTips[tip.ItemID] = [2]int64{tip.Marginal, tip.Alone}
		want(t, "saving of the tip", tip.Saving, tip.Alone-tip.Marginal)
	}
	want(t, "comparisons", gotOthers, others)
	want(t, "tips", gotTips, tips)
}

var shopIDs = []string{"a", "b", "c", "d", "e"}

func ptr(v int64) *int64 { return &v }

// auditInput makes a random case. Coarse amounts give many equally good plans.
func auditInput(r *rand.Rand, items int) plan.Input {
	unit, most := int64(1000), int64(8)
	if r.IntN(2) == 0 {
		unit, most = 1, 8000
	}
	amount := func(times int64) int64 { return unit * r.Int64N(most*times) }
	in := plan.Input{Rules: map[string]plan.Rule{}}
	shops := shopIDs[:1+r.IntN(len(shopIDs))]
	for _, id := range shops {
		switch r.IntN(4) {
		case 0:
			in.Rules[id] = plan.Rule{Fee: amount(1), Estimate: r.IntN(2) == 0}
		case 1, 2:
			in.Rules[id] = plan.Rule{Fee: amount(1), FreeFrom: ptr(amount(int64(items))), Estimate: r.IntN(4) == 0}
		}
	}
	for i := range items {
		it := plan.Item{ID: fmt.Sprint("i", i), Quantity: 1 + r.Int64N(2), Priority: plan.Now, Group: shop.GroupCompare}
		switch r.IntN(8) {
		case 0:
			it.Group = shop.GroupBambuLab
		case 1:
			it.Group = shop.GroupAliExpress
		case 2, 3:
			it.Priority = plan.Later
		}
		base := amount(1)
		for o := range r.IntN(2*len(shops) + 1) {
			of := plan.Offer{ID: fmt.Sprint("o", o), ShopID: shops[r.IntN(len(shops))], PriceEstimate: r.IntN(5) == 0}
			of.Stock = []shop.Stock{shop.StockIn, shop.StockIn, shop.StockIn, shop.StockUnknown, "", shop.StockOut}[r.IntN(6)]
			if r.IntN(12) > 0 {
				of.UnitPrice = ptr(base + unit*r.Int64N(most/2))
			}
			if r.IntN(2) == 0 {
				of.Shipping = ptr(amount(1))
			}
			it.Offers = append(it.Offers, of)
		}
		in.Items = append(in.Items, it)
	}
	return in
}

func TestAudit(t *testing.T) {
	cases := 10000
	if testing.Short() {
		cases = 1000
	}
	comparisons, tips := 0, 0
	for seed := range cases {
		r := rand.New(rand.NewPCG(uint64(seed), 8))
		in := auditInput(r, 1+r.IntN(9))
		res, err := plan.Compute(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		audit(t, in, res)
		if t.Failed() {
			t.Fatalf("seed %d", seed)
		}
		comparisons += len(res.Comparisons)
		tips += len(res.Tips)
	}
	if comparisons < cases/2 || tips < cases/4 {
		t.Errorf("the cases are too easy: %d comparisons, %d tips", comparisons, tips)
	}
}

// TestOnlyTheItemsDecideThePlan adds things that must not matter. Several plans are
// often equally good, and even then the same one must come out.
func TestOnlyTheItemsDecideThePlan(t *testing.T) {
	cases := 40000
	if testing.Short() {
		cases = 4000
	}
	for seed := range cases {
		r := rand.New(rand.NewPCG(uint64(seed), 9))
		in := auditInput(r, 2+r.IntN(8))
		bare := plan.Input{Rules: map[string]plan.Rule{}}
		for _, it := range in.Items {
			if it.Priority == plan.Now && it.Group == shop.GroupCompare {
				it.Offers = slices.DeleteFunc(slices.Clone(it.Offers), func(o plan.Offer) bool { return !usable(o) && o.Stock == shop.StockOut })
				bare.Items = append(bare.Items, it)
				for _, o := range it.Offers {
					if rule, ok := in.Rules[o.ShopID]; ok {
						bare.Rules[o.ShopID] = rule
					}
				}
			}
		}
		with, err := plan.Compute(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		without, err := plan.Compute(context.Background(), bare)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(with.Compare.Orders, without.Compare.Orders) {
			t.Fatalf("seed %d: got %+v, want %+v", seed, with.Compare.Orders, without.Compare.Orders)
		}
	}
}
