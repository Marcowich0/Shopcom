package plan

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

func offer(shopID string, price int64) Offer {
	return Offer{ID: "at " + shopID, ShopID: shopID, UnitPrice: &price, Stock: shop.StockIn}
}

func stating(o Offer, shipping int64) Offer {
	o.Shipping = &shipping
	return o
}

func named(o Offer, id string) Offer {
	o.ID = id
	return o
}

func item(id string, offers ...Offer) Item {
	return Item{ID: id, Quantity: 1, Priority: Now, Group: shop.GroupCompare, Offers: offers}
}

func compute(t *testing.T, in Input) Result {
	t.Helper()
	res, err := Compute(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []GroupPlan{res.Compare, res.BambuLab, res.AliExpress} {
		if !g.Proven {
			t.Fatal("not proven")
		}
	}
	if !res.Complete {
		t.Fatal("not complete")
	}
	return res
}

// where lists "item@shop" pairs of a plan.
func where(g GroupPlan) map[string]string {
	m := map[string]string{}
	for _, o := range g.Orders {
		for _, l := range o.Lines {
			m[l.ItemID] = o.ShopID
		}
	}
	return m
}

func want[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}

func TestFreeShippingBeatsCheapestEach(t *testing.T) {
	res := compute(t, Input{
		Items: []Item{
			item("card", offer("a", 30000), offer("b", 29500)),
			item("cable", offer("a", 20000), offer("c", 19500)),
		},
		Rules: map[string]Rule{"a": {Fee: 3900, FreeFrom: ptr(50000)}, "b": {Fee: 3900}, "c": {Fee: 2900}},
	})
	g := res.Compare
	want(t, "total", g.Total, 50000)
	want(t, "items", g.ItemsTotal, 50000)
	want(t, "shipping", g.ShippingTotal, 0)
	want(t, "where", where(g), map[string]string{"card": "a", "cable": "a"})
	want(t, "left to free shipping", *g.Orders[0].ToFreeShipping, 0)
	want(t, "source", g.Orders[0].ShippingSource, ShippingFromRule)
	want(t, "estimate", g.Estimate, false)
	// Everything at shop a is the plan itself, so only the naive way is shown.
	want(t, "comparisons", res.Comparisons, []Comparison{
		{Kind: CheapestEach, Total: 29500 + 19500 + 3900 + 2900, Orders: 2, Saving: 5800},
	})
}

func TestPayingMoreForAnItemReachesTheLimit(t *testing.T) {
	// The same item is listed twice at one shop. The dearer one is free to ship.
	res := compute(t, Input{
		Items: []Item{item("disk", named(offer("a", 48000), "cheap"), named(offer("a", 50000), "dear"))},
		Rules: map[string]Rule{"a": {Fee: 4900, FreeFrom: ptr(50000)}},
	})
	want(t, "total", res.Compare.Total, 50000)
	want(t, "offer", res.Compare.Orders[0].Lines[0].OfferID, "dear")
}

func TestLimitIsOnTheSubtotalAndInclusive(t *testing.T) {
	in := Input{
		Items: []Item{item("a", offer("s", 10000))},
		Rules: map[string]Rule{"s": {Fee: 100, FreeFrom: ptr(30000)}},
	}
	in.Items[0].Quantity = 3
	g := compute(t, in).Compare
	want(t, "total with three", g.Total, 30000)
	want(t, "line", g.Orders[0].Lines[0], Line{ItemID: "a", OfferID: "at s", Quantity: 3, UnitPrice: 10000, Total: 30000})
	in.Items[0].Quantity = 2
	g = compute(t, in).Compare
	want(t, "total with two", g.Total, 20100)
	want(t, "left to free shipping", *g.Orders[0].ToFreeShipping, 10000)
}

func TestPageShippingCountsHighestOnce(t *testing.T) {
	g := compute(t, Input{Items: []Item{
		item("a", stating(offer("s", 1000), 2900)),
		item("b", stating(offer("s", 1000), 4900)),
		item("c", stating(offer("s", 1000), 3900)),
	}}).Compare
	want(t, "shipping", g.ShippingTotal, 4900)
	want(t, "source", g.Orders[0].ShippingSource, ShippingFromPage)
	want(t, "estimate", g.Estimate, false)
	want(t, "limit", g.Orders[0].ToFreeShipping, nil)
}

func TestPageShippingIsUsedWhenOnlySomeStateIt(t *testing.T) {
	g := compute(t, Input{Items: []Item{
		item("a", stating(offer("s", 1000), 2900)),
		item("b", offer("s", 1000)),
	}}).Compare
	want(t, "shipping", g.ShippingTotal, 2900)
	want(t, "source", g.Orders[0].ShippingSource, ShippingFromPage)
	want(t, "estimate", g.Orders[0].ShippingEstimate, true)
}

func TestAnItemCanMoveToKeepShippingLow(t *testing.T) {
	// Buying b at s as well would raise shipping for the order from 10 to 90 kr.
	g := compute(t, Input{Items: []Item{
		item("a", stating(offer("s", 10000), 1000)),
		item("b", stating(offer("s", 10000), 9000), stating(offer("t", 11000), 2000)),
	}}).Compare
	want(t, "total", g.Total, 24000)
	want(t, "where", where(g), map[string]string{"a": "s", "b": "t"})
}

func TestShippingFromAnOldPageIsAnEstimate(t *testing.T) {
	old := stating(offer("s", 1000), 2900)
	old.PriceEstimate = true
	in := Input{Items: []Item{item("a", old), item("b", stating(offer("s", 1000), 4900))}}
	want(t, "from the page", compute(t, in).Compare.Orders[0].ShippingEstimate, true)
	// The rule does not come from the page.
	in.Rules = map[string]Rule{"s": {Fee: 3000}}
	want(t, "from a rule", compute(t, in).Compare.Orders[0].ShippingEstimate, false)
}

func TestUnconfirmedRuleIsAnEstimate(t *testing.T) {
	g := compute(t, Input{
		Items: []Item{item("a", offer("s", 1000))},
		Rules: map[string]Rule{"s": {Fee: 3000, Estimate: true}},
	}).Compare
	want(t, "source", g.Orders[0].ShippingSource, ShippingFromRule)
	want(t, "shipping estimate", g.Orders[0].ShippingEstimate, true)
	want(t, "estimate", g.Estimate, true)
}

func TestNothingIsMissingWhenShippingIsFree(t *testing.T) {
	g := compute(t, Input{
		Items: []Item{item("a", offer("s", 1000))},
		Rules: map[string]Rule{"s": {FreeFrom: ptr(50000)}},
	}).Compare
	want(t, "left to free shipping", *g.Orders[0].ToFreeShipping, 0)
}

func TestDefaultShippingAndRuleOrder(t *testing.T) {
	g := compute(t, Input{Items: []Item{item("a", offer("s", 1000))}}).Compare
	want(t, "default shipping", g.ShippingTotal, 5000)
	want(t, "source", g.Orders[0].ShippingSource, ShippingFromDefault)
	want(t, "estimate", g.Estimate, true)

	// A rule wins over what the page says.
	g = compute(t, Input{
		Items: []Item{item("a", stating(offer("s", 1000), 100))},
		Rules: map[string]Rule{"s": {Fee: 3000}},
	}).Compare
	want(t, "rule shipping", g.ShippingTotal, 3000)
	want(t, "source", g.Orders[0].ShippingSource, ShippingFromRule)
}

func TestTies(t *testing.T) {
	// 100 + 100 at two shops with shipping 50 each, or 150 + 150 at one that ships free.
	in := Input{
		Items: []Item{
			item("a", offer("s", 10000), offer("u", 15000)),
			item("b", offer("t", 10000), offer("u", 15000)),
		},
		Rules: map[string]Rule{"u": {}},
	}
	res := compute(t, in)
	want(t, "total", res.Compare.Total, 30000)
	want(t, "orders", len(res.Compare.Orders), 1)
	want(t, "comparisons with the same total", len(res.Comparisons), 0)

	// With the same number of orders, known stock wins.
	unknown := offer("a", 1000)
	unknown.Stock = shop.StockUnknown
	g := compute(t, Input{Items: []Item{item("a", unknown, offer("b", 1000))}}).Compare
	want(t, "where", where(g), map[string]string{"a": "b"})
	want(t, "stock unknown", g.Orders[0].Lines[0].StockUnknown, false)
}

func TestUnknownStockIsUsedAndMarked(t *testing.T) {
	cheap := offer("a", 1000)
	cheap.Stock = shop.StockUnknown
	cheap.PriceEstimate = true
	g := compute(t, Input{
		Items: []Item{item("a", cheap, offer("b", 1100))},
		Rules: map[string]Rule{"a": {}, "b": {}},
	}).Compare
	l := g.Orders[0].Lines[0]
	if g.Orders[0].ShopID != "a" || !l.StockUnknown || !l.PriceEstimate || !g.Estimate {
		t.Errorf("got %+v", g)
	}
}

func TestUnavailable(t *testing.T) {
	out := offer("a", 1000)
	out.Stock = shop.StockOut
	noPrice := offer("b", 0)
	noPrice.UnitPrice = nil
	outNoPrice := noPrice
	outNoPrice.Stock = shop.StockOut
	res := compute(t, Input{Items: []Item{
		item("z", out),
		item("fine", offer("a", 1000)),
		item("new"),
		item("half", out, noPrice),
		item("gone", out, outNoPrice),
	}})
	want(t, "unavailable", res.Compare.Unavailable, []Unavailable{
		{"z", OutOfStock}, {"new", NoPrice}, {"half", NoPrice}, {"gone", OutOfStock},
	})
	want(t, "total", res.Compare.Total, 6000)
}

func TestGroupsAreSeparate(t *testing.T) {
	bambu, ali := item("pla", offer("bambulab", 15000)), item("camera", offer("aliexpress", 9000))
	bambu.Group, ali.Group = shop.GroupBambuLab, shop.GroupAliExpress
	later := bambu
	later.ID, later.Priority = "petg", Later
	res := compute(t, Input{
		Items: []Item{bambu, item("card", offer("a", 1000)), ali, later},
		Rules: map[string]Rule{"bambulab": {Fee: 7000, FreeFrom: ptr(30000)}},
	})
	want(t, "compare", res.Compare.Total, 6000)
	want(t, "bambulab", res.BambuLab.Total, 22000)
	want(t, "aliexpress", res.AliExpress.Total, 14000)
	want(t, "tips", len(res.Tips), 0)
}

func TestOneShopComparison(t *testing.T) {
	res := compute(t, Input{
		Items: []Item{
			item("a", offer("s", 10000), offer("t", 20000), offer("u", 11000)),
			item("b", offer("s", 30000), offer("t", 10000)),
		},
		Rules: map[string]Rule{"s": {}, "t": {}, "u": {}},
	})
	want(t, "total", res.Compare.Total, 20000)
	want(t, "comparisons", res.Comparisons, []Comparison{
		{Kind: OneShop, ShopID: "t", Total: 30000, Orders: 1, Saving: 10000},
		{Kind: OneShop, ShopID: "s", Total: 40000, Orders: 1, Saving: 20000},
	})
}

func TestCheapestEachUsesEqualPricesWell(t *testing.T) {
	// Buying both at t is the plan, and also the cheapest price for each.
	res := compute(t, Input{Items: []Item{
		item("a", offer("s", 10000), offer("t", 10000)),
		item("b", offer("t", 10000)),
	}})
	want(t, "total", res.Compare.Total, 25000)
	want(t, "comparisons", len(res.Comparisons), 0)
}

func TestATipCanMoveTheOtherItems(t *testing.T) {
	desk := item("desk", offer("t", 40000))
	desk.Priority = Later
	in := Input{
		Items: []Item{item("card", offer("s", 10000), offer("t", 10500)), desk},
		Rules: map[string]Rule{"s": {Fee: 3900}, "t": {Fee: 4900, FreeFrom: ptr(50000)}},
	}
	res := compute(t, in)
	want(t, "where", where(res.Compare), map[string]string{"card": "s"})
	// Both at t cost 505 kr. The plan is 139 kr., and the desk alone 449 kr.
	want(t, "tips", res.Tips, []Tip{{ItemID: "desk", OfferID: "at t", ShopID: "t", Marginal: 36600, Alone: 44900, Saving: 8300}})
	in.Items[1].Priority = Now
	want(t, "total with the desk", compute(t, in).Compare.Total, res.Compare.Total+36600)
}

func TestTips(t *testing.T) {
	cable, lamp, desk := item("cable", offer("s", 5000), offer("t", 4000)), item("lamp", offer("s", 10000)), item("desk", offer("t", 90000))
	cable.Priority, lamp.Priority, desk.Priority = Later, Later, Later
	in := Input{
		Items: []Item{item("card", offer("s", 41000)), cable, lamp, desk},
		Rules: map[string]Rule{"s": {Fee: 4900, FreeFrom: ptr(50000)}, "t": {Fee: 3000, FreeFrom: ptr(60000)}},
	}
	res := compute(t, in)
	want(t, "plan", res.Compare.Total, 45900) // Later items do not change it
	want(t, "tips", res.Tips, []Tip{
		// The lamp brings the order to 510 kr., which ships free.
		{ItemID: "lamp", OfferID: "at s", ShopID: "s", Marginal: 5100, Alone: 14900, Saving: 9800},
		// The cable goes along for its own price; alone it is 40 + 30 kr. at t.
		{ItemID: "cable", OfferID: "at s", ShopID: "s", Marginal: 5000, Alone: 7000, Saving: 2000},
	})
	in.Items = in.Items[1:]
	want(t, "tips without a plan", len(compute(t, in).Tips), 0)
}

func TestEmpty(t *testing.T) {
	res := compute(t, Input{})
	if res.Compare.Total != 0 || len(res.Compare.Orders) != 0 || len(res.Comparisons) != 0 {
		t.Errorf("got %+v", res)
	}
}

func TestInvalidInput(t *testing.T) {
	good := func() Input {
		return Input{Items: []Item{item("a", offer("s", 1000))}, Rules: map[string]Rule{"s": {Fee: 1, FreeFrom: ptr(1)}}}
	}
	for name, spoil := range map[string]func(*Input){
		"zero quantity":      func(in *Input) { in.Items[0].Quantity = 0 },
		"negative quantity":  func(in *Input) { in.Items[0].Quantity = -1 },
		"negative price":     func(in *Input) { in.Items[0].Offers[0].UnitPrice = ptr(-1) },
		"negative shipping":  func(in *Input) { in.Items[0].Offers[0].Shipping = ptr(-1) },
		"negative fee":       func(in *Input) { in.Rules["s"] = Rule{Fee: -1} },
		"negative limit":     func(in *Input) { in.Rules["s"] = Rule{FreeFrom: ptr(-1)} },
		"no item ID":         func(in *Input) { in.Items[0].ID = "" },
		"no offer ID":        func(in *Input) { in.Items[0].Offers[0].ID = "" },
		"no shop":            func(in *Input) { in.Items[0].Offers[0].ShopID = "" },
		"same item twice":    func(in *Input) { in.Items = append(in.Items, in.Items[0]) },
		"same offer twice":   func(in *Input) { in.Items[0].Offers = append(in.Items[0].Offers, in.Items[0].Offers[0]) },
		"unknown priority":   func(in *Input) { in.Items[0].Priority = "" },
		"unknown group":      func(in *Input) { in.Items[0].Group = "other" },
		"unknown stock word": func(in *Input) { in.Items[0].Offers[0].Stock = "maybe" },
	} {
		in := good()
		spoil(&in)
		if _, err := Compute(context.Background(), in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	for name, spoil := range map[string]func(*Input){
		"price times quantity": func(in *Input) { in.Items[0].Offers[0].UnitPrice = ptr(math.MaxInt64); in.Items[0].Quantity = 3 },
		"price":                func(in *Input) { in.Items[0].Offers[0].UnitPrice = ptr(1 << 51) },
		"fee":                  func(in *Input) { in.Rules["s"] = Rule{Fee: math.MaxInt64} },
	} {
		in := good()
		spoil(&in)
		if _, err := Compute(context.Background(), in); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	// Amounts that play no part in the plan do not stand in its way.
	out, later := item("b", offer("s", 1<<51), offer("t", 1000)), item("c", offer("s", 1<<51))
	out.Offers[0].Stock, later.Priority = shop.StockOut, Later
	in := good()
	in.Items, in.Rules["other"] = append(in.Items, out, later), Rule{Fee: math.MaxInt64}
	want(t, "total", compute(t, in).Compare.Total, 1000+1000+5000)

	in = good()
	in.Rules["s"] = Rule{Fee: 10, FreeFrom: ptr(math.MaxInt64)}
	want(t, "limit that is never reached", compute(t, in).Compare.Total, 1010)
}

// Rounding errors grow with the amounts. The answer must stay exact.
func TestHugeAmounts(t *testing.T) {
	for seed := range 2000 {
		in := randomInput(rand.New(rand.NewPCG(uint64(seed), 5)))
		for i := range in.Items {
			in.Items[i].Priority = Now
			for j := range in.Items[i].Offers {
				if p := in.Items[i].Offers[j].UnitPrice; p != nil {
					*p += 1 << 44
				}
			}
		}
		for id, r := range in.Rules {
			if r.FreeFrom != nil {
				*r.FreeFrom += int64(seed%4) << 44
				in.Rules[id] = r
			}
		}
		g := compute(t, in).Compare
		items := available(in, Now)
		if got, best := planScore(t, items, in.Rules, g), bruteForce(items, in.Rules, ""); got != best {
			t.Fatalf("seed %d: got %+v, want %+v", seed, got, best)
		}
	}
}

func TestInputOrderDoesNotMatter(t *testing.T) {
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 6))
		in := randomInput(r)
		first := compute(t, in)
		r.Shuffle(len(in.Items), func(i, j int) { in.Items[i], in.Items[j] = in.Items[j], in.Items[i] })
		for _, it := range in.Items {
			r.Shuffle(len(it.Offers), func(i, j int) { it.Offers[i], it.Offers[j] = it.Offers[j], it.Offers[i] })
		}
		second := compute(t, in)
		if !reflect.DeepEqual(where(first.Compare), where(second.Compare)) ||
			!reflect.DeepEqual(first.Tips, second.Tips) || !reflect.DeepEqual(first.Comparisons, second.Comparisons) {
			t.Fatalf("seed %d: the plan depends on the order of the input", seed)
		}
	}
}

// TestLarge checks what must hold for cases that are too large for brute force.
func TestLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("takes long with the race detector")
	}
	for _, p := range profiles {
		t.Run(p.name, func(t *testing.T) {
			p.later = min(p.later, 10) // the benchmark covers more
			for seed := uint64(1); seed <= 2; seed++ {
				in := p.input(seed)
				res := compute(t, in)
				items := available(in, Now)
				best := planScore(t, items, in.Rules, res.Compare)
				for _, c := range res.Comparisons {
					if c.Total <= best.total {
						t.Errorf("seed %d: %s at %s is better", seed, c.Kind, c.ShopID)
					}
				}
				// No change to up to three items may improve the plan.
				chosen := make([]Offer, len(items))
				for i, it := range items {
					for _, o := range res.Compare.Orders {
						for _, l := range o.Lines {
							if l.ItemID != it.ID {
								continue
							}
							for _, of := range it.Offers {
								if of.ID == l.OfferID {
									chosen[i] = of
								}
							}
						}
					}
				}
				r := rand.New(rand.NewPCG(seed, 7))
				for range 5000 {
					other := append([]Offer(nil), chosen...)
					for range 1 + r.IntN(3) {
						i := r.IntN(len(items))
						other[i] = items[i].Offers[r.IntN(len(items[i].Offers))]
					}
					if s := scoreOf(items, other, in.Rules); s.less(best) {
						t.Fatalf("seed %d: %+v beats %+v", seed, s, best)
					}
				}
				// Taking an item away can lose free shipping at one shop, but no more.
				less := in
				less.Items = in.Items[1:]
				if got := compute(t, less).Compare.Total; got > best.total+maxFee(in) {
					t.Errorf("seed %d: one item less costs %d against %d", seed, got, best.total)
				}
			}
		})
	}
}

func maxFee(in Input) int64 {
	most := DefaultShipping
	for _, r := range in.Rules {
		most = max(most, r.Fee)
	}
	return most
}

func TestDeadline(t *testing.T) {
	in := profile{items: 200, shops: 14, perItem: 14, spread: 0.4, low: 3000, high: 6000, round: 1, later: 50,
		rule: limits(60000, 90000), stated: nothingStated}.input(1)
	items := available(in, Now)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, ctx := range map[string]context.Context{"already over": ctx, "short": timeout(t, 100*time.Millisecond)} {
		start := time.Now()
		res, err := Compute(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: took %v", name, took)
		}
		if res.Compare.Proven || res.Complete {
			t.Errorf("%s: proven %v, complete %v", name, res.Compare.Proven, res.Complete)
		}
		best := planScore(t, items, in.Rules, res.Compare)
		for _, c := range res.Comparisons {
			if c.Saving <= 0 || c.Total-c.Saving != best.total {
				t.Errorf("%s: comparison %+v", name, c)
			}
		}
	}
}

func timeout(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func ExampleCompute() {
	price := func(v int64) *int64 { return &v }
	res, _ := Compute(context.Background(), Input{
		Items: []Item{{
			ID: "memory card", Quantity: 1, Priority: Now, Group: shop.GroupCompare,
			Offers: []Offer{
				{ID: "1", ShopID: "proshop", UnitPrice: price(35100), Stock: shop.StockIn},
				{ID: "2", ShopID: "computersalg", UnitPrice: price(29200), Stock: shop.StockIn},
			},
		}},
		Rules: map[string]Rule{"proshop": {Fee: 3900}, "computersalg": {Fee: 4900}},
	})
	fmt.Println(res.Compare.Orders[0].ShopID, res.Compare.Total, res.Compare.Proven)
	// Output: computersalg 34100 true
}
