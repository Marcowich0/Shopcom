package plan

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// The checks in this file share no code with the solver: the cost of a choice is
// worked out here straight from the spec, and every choice is tried.

// score is what plans are compared by, in order.
type score struct {
	total     int64
	orders    int
	uncertain int
}

func (a score) less(b score) bool {
	if a.total != b.total {
		return a.total < b.total
	}
	if a.orders != b.orders {
		return a.orders < b.orders
	}
	return a.uncertain < b.uncertain
}

var impossible = score{total: math.MaxInt64}

func scoreOf(items []Item, chosen []Offer, rules map[string]Rule) score {
	var s score
	subtotal := map[string]int64{}
	stated := map[string]int64{}
	for i, o := range chosen {
		subtotal[o.ShopID] += *o.UnitPrice * items[i].Quantity
		if o.Shipping != nil {
			if v, ok := stated[o.ShopID]; !ok || *o.Shipping > v {
				stated[o.ShopID] = *o.Shipping
			}
		}
		if o.Stock != shop.StockIn {
			s.uncertain++
		}
		if o.PriceEstimate {
			s.uncertain++
		}
	}
	for id, sum := range subtotal {
		s.orders++
		s.total += sum
		if rule, ok := rules[id]; ok {
			if rule.FreeFrom == nil || sum < *rule.FreeFrom {
				s.total += rule.Fee
			}
		} else if fee, ok := stated[id]; ok {
			s.total += fee
		} else {
			s.total += 5000
		}
	}
	return s
}

func usable(it Item, only string) []Offer {
	var out []Offer
	for _, o := range it.Offers {
		if o.UnitPrice != nil && o.Stock != shop.StockOut && (only == "" || o.ShopID == only) {
			out = append(out, o)
		}
	}
	return out
}

// bruteForce tries every choice of offers, limited to one shop if only is set.
func bruteForce(items []Item, rules map[string]Rule, only string) score {
	best := impossible
	chosen := make([]Offer, len(items))
	var try func(i int)
	try = func(i int) {
		if i == len(items) {
			if s := scoreOf(items, chosen, rules); s.less(best) {
				best = s
			}
			return
		}
		for _, o := range usable(items[i], only) {
			chosen[i] = o
			try(i + 1)
		}
	}
	try(0)
	return best
}

// planScore checks that g is a consistent plan for items and scores it.
func planScore(t testing.TB, items []Item, rules map[string]Rule, g GroupPlan) score {
	t.Helper()
	chosen := make([]Offer, len(items))
	seen := map[string]bool{}
	shops := map[string]bool{}
	for _, o := range g.Orders {
		if shops[o.ShopID] {
			t.Fatalf("two orders at %s", o.ShopID)
		}
		shops[o.ShopID] = true
		for _, l := range o.Lines {
			i := slices.IndexFunc(items, func(it Item) bool { return it.ID == l.ItemID })
			if i < 0 || seen[l.ItemID] {
				t.Fatalf("item %s should not be here, or is here twice", l.ItemID)
			}
			seen[l.ItemID] = true
			offers := usable(items[i], o.ShopID)
			j := slices.IndexFunc(offers, func(of Offer) bool { return of.ID == l.OfferID })
			if j < 0 {
				t.Fatalf("offer %s is not usable at %s", l.OfferID, o.ShopID)
			}
			chosen[i] = offers[j]
			if l.Total != *offers[j].UnitPrice*items[i].Quantity {
				t.Fatalf("wrong line total %d", l.Total)
			}
		}
	}
	if len(seen) != len(items) {
		t.Fatalf("%d of %d items in the plan", len(seen), len(items))
	}
	s := scoreOf(items, chosen, rules)
	if g.Total != s.total || g.ItemsTotal+g.ShippingTotal != g.Total || len(g.Orders) != s.orders {
		t.Fatalf("plan says %d (%d + %d) in %d orders, want %+v",
			g.Total, g.ItemsTotal, g.ShippingTotal, len(g.Orders), s)
	}
	return s
}

func ptr(v int64) *int64 { return &v }

// randomInput makes a small case. Few distinct amounts give many ties; the
// profiles aim at different parts of the solver.
func randomInput(r *rand.Rand) Input {
	in := Input{Rules: map[string]Rule{}}
	nItems := 1 + r.IntN(6)
	nShops := 1 + r.IntN(5)
	step := []int64{1, 7, 500, 1000, 5000}[r.IntN(5)]
	top := 1 + r.IntN(30)
	amount := func() int64 { return step * int64(r.IntN(top)) }
	fee := func() int64 {
		if r.IntN(3) == 0 {
			return []int64{0, 2900, 4900, 5000, 5900}[r.IntN(5)]
		}
		return step * int64(r.IntN(8))
	}
	ruleOdds := r.IntN(4) // 0: none, 3: all
	for s := range nShops {
		if r.IntN(3) >= ruleOdds {
			continue
		}
		rule := Rule{Fee: fee()}
		if r.IntN(4) > 0 {
			rule.FreeFrom = ptr(step * int64(r.IntN(top*3)))
		}
		in.Rules[fmt.Sprint("s", s)] = rule
	}
	similar := r.IntN(2) == 0 // nearly the same price everywhere
	for i := range nItems {
		it := Item{ID: fmt.Sprint("i", i), Quantity: 1 + int64(r.IntN(3)), Priority: Now, Group: shop.GroupCompare}
		if r.IntN(5) == 0 {
			it.Priority = Later
		}
		base := amount()
		for o := range r.IntN(6) {
			of := Offer{ID: fmt.Sprint("o", o), ShopID: fmt.Sprint("s", r.IntN(nShops)), Stock: shop.StockIn}
			price := amount()
			if similar {
				price = base + step*int64(r.IntN(3))
			}
			of.UnitPrice = &price
			switch r.IntN(12) {
			case 0:
				of.Stock = shop.StockOut
			case 1:
				of.Stock = shop.StockUnknown
			case 2:
				of.Stock = ""
			case 3:
				of.UnitPrice = nil
			case 4:
				of.PriceEstimate = true
			}
			if r.IntN(3) > 0 {
				of.Shipping = ptr(fee())
			}
			it.Offers = append(it.Offers, of)
		}
		in.Items = append(in.Items, it)
	}
	return in
}

func available(in Input, p Priority) []Item {
	var out []Item
	for _, it := range in.Items {
		if it.Priority == p && len(usable(it, "")) > 0 {
			out = append(out, it)
		}
	}
	return out
}

func TestAgainstBruteForce(t *testing.T) {
	cases := 60000
	if testing.Short() {
		cases = 5000
	}
	var tips, branched, comparisons int
	for seed := range cases {
		r := rand.New(rand.NewPCG(uint64(seed), 1))
		in := randomInput(r)
		res, err := Compute(context.Background(), in)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		if !res.Compare.Proven || !res.Complete {
			t.Fatalf("seed %d: not proven", seed)
		}
		now := available(in, Now)
		best := bruteForce(now, in.Rules, "")
		if got := planScore(t, now, in.Rules, res.Compare); got != best {
			t.Fatalf("seed %d: got %+v, want %+v\n%+v", seed, got, best, in)
		}
		if res.Compare.Proven && len(res.Compare.Orders) > 1 {
			branched++
		}

		// One shop for everything.
		want := map[string]int64{}
		for s := range 5 {
			id := fmt.Sprint("s", s)
			if sc := bruteForce(now, in.Rules, id); len(now) > 0 && sc != impossible && sc.total > best.total {
				want[id] = sc.total
			}
		}
		for _, c := range res.Comparisons {
			comparisons++
			if c.Saving <= 0 || c.Saving != c.Total-best.total {
				t.Fatalf("seed %d: comparison %+v against %d", seed, c, best.total)
			}
			if c.Kind != OneShop {
				continue
			}
			if want[c.ShopID] != c.Total || c.Orders != 1 {
				t.Fatalf("seed %d: comparison %+v, want %d", seed, c, want[c.ShopID])
			}
			delete(want, c.ShopID)
		}
		if len(want) > 0 {
			t.Fatalf("seed %d: missing comparisons %v", seed, want)
		}

		// Tips.
		saving := map[string]int64{}
		for _, it := range available(in, Later) {
			alone := bruteForce([]Item{it}, in.Rules, "")
			with := bruteForce(append(slices.Clone(now), it), in.Rules, "")
			if v := alone.total - (with.total - best.total); v > 0 {
				saving[it.ID] = v
			}
		}
		for _, tip := range res.Tips {
			tips++
			if saving[tip.ItemID] != tip.Saving || tip.Alone-tip.Marginal != tip.Saving {
				t.Fatalf("seed %d: tip %+v, want saving %d", seed, tip, saving[tip.ItemID])
			}
			delete(saving, tip.ItemID)
		}
		if len(saving) > 0 {
			t.Fatalf("seed %d: missing tips %v", seed, saving)
		}
	}
	if tips < cases/50 || branched < cases/20 || comparisons < cases/20 {
		t.Errorf("the cases are too easy: %d tips, %d plans with several orders, %d comparisons", tips, branched, comparisons)
	}
}

// TestSearchAgainstBruteForce leaves the bounds and branches on their own. The local
// search is all but turned off, because it finds the best plan of a small case so
// often that it would hide a bound that is too high. The cutoff is just above the
// best cost, which makes the search throw away as much as it can.
func TestSearchAgainstBruteForce(t *testing.T) {
	cases := 40000
	if testing.Short() {
		cases = 4000
	}
	deep := 0
	for seed := range cases {
		in := randomInput(rand.New(rand.NewPCG(uint64(seed), 2)))
		for i := range in.Items {
			in.Items[i].Priority = Now
		}
		now, _, _, err := prepare(in)
		if err != nil {
			t.Fatal(err)
		}
		items := now[shop.GroupCompare]
		if len(items) == 0 {
			continue
		}
		sc, err := newScale(items, in.Rules)
		if err != nil {
			t.Fatal(err)
		}
		best := bruteForce(available(in, Now), in.Rules, "")
		want := best.total*sc.unit + int64(best.orders)*sc.order + int64(best.uncertain)

		p := newProblem(items, in.Rules, sc)
		s := newSearch(p, want+1, func() bool { return false })
		moves := make([][]int32, p.items)
		for i, opts := range p.byItem {
			moves[i] = opts[:1]
		}
		s.basket.moves, s.scratch.moves, s.guided.moves = moves, moves, moves
		s.nextShake = math.MaxInt
		s.warm = true
		prices := make([]float64, p.items)
		if seed%2 == 0 {
			for i, opts := range p.byItem {
				prices[i] = float64(p.options[opts[0]].cost)
			}
		}
		s.visit(s.fullNode(), prices, 10, false)
		s.finish()
		if s.best == nil || s.limit != want {
			t.Fatalf("seed %d: found %v with cost %d, want %d\n%+v", seed, s.best, s.limit, want, in)
		}
		if s.nodes > 1 {
			deep++
		}
	}
	if deep < cases/40 {
		t.Errorf("only %d cases needed branching", deep)
	}
}

// oracle finds the cheapest score for cases that are too large for bruteForce, by
// adding one item at a time and keeping the best score for every state the orders
// can be in. It is slow, simple, and unrelated to how the solver works.
func oracle(items []Item, rules map[string]Rule, shops []string) score {
	type order struct {
		subtotal int64 // counted up to the free shipping limit
		stated   int64 // highest stated shipping, or -1
		used     bool
	}
	type state [4]order
	states := map[state]score{{}: {}}
	for _, it := range items {
		next := map[state]score{}
		for st, sc := range states {
			for _, o := range usable(it, "") {
				line := *o.UnitPrice * it.Quantity
				s := slices.Index(shops, o.ShopID)
				st, sc := st, sc
				if !st[s].used {
					st[s] = order{used: true, stated: -1}
					sc.orders++
				}
				if rule, ok := rules[o.ShopID]; !ok {
					if o.Shipping != nil {
						st[s].stated = max(st[s].stated, *o.Shipping)
					}
				} else if rule.FreeFrom != nil {
					st[s].subtotal = min(*rule.FreeFrom, st[s].subtotal+line)
				}
				sc.total += line
				if o.Stock != shop.StockIn {
					sc.uncertain++
				}
				if o.PriceEstimate {
					sc.uncertain++
				}
				if old, ok := next[st]; !ok || sc.less(old) {
					next[st] = sc
				}
			}
		}
		states = next
	}
	best := impossible
	for st, sc := range states {
		for s, id := range shops {
			if !st[s].used {
				continue
			}
			if rule, ok := rules[id]; ok {
				if rule.FreeFrom == nil || st[s].subtotal < *rule.FreeFrom {
					sc.total += rule.Fee
				}
			} else if st[s].stated >= 0 {
				sc.total += st[s].stated
			} else {
				sc.total += 5000
			}
		}
		if sc.less(best) {
			best = sc
		}
	}
	return best
}

func TestMediumAgainstOracle(t *testing.T) {
	cases := 400
	if testing.Short() {
		cases = 40
	}
	shops := []string{"a", "b", "c", "d"}
	branched := 0
	for seed := range cases {
		r := rand.New(rand.NewPCG(uint64(seed), 4))
		in := Input{Rules: map[string]Rule{}}
		// Small numbers keep the oracle fast. A step of 100 brings the default
		// shipping into the same range as the prices.
		step := []int64{1, 100, 1000}[r.IntN(3)]
		for _, id := range shops {
			switch r.IntN(5) {
			case 0: // no rule
			case 1:
				in.Rules[id] = Rule{Fee: step * int64(r.IntN(12))}
			default:
				in.Rules[id] = Rule{Fee: step * int64(1+r.IntN(12)), FreeFrom: ptr(step * int64(10+r.IntN(40)))}
			}
		}
		for i := range 8 + r.IntN(6) {
			it := Item{ID: fmt.Sprintf("i%02d", i), Quantity: 1, Priority: Now, Group: shop.GroupCompare}
			base := 3 + int64(r.IntN(12))
			for o := range 2 + r.IntN(4) {
				price := step * (base + int64(r.IntN(4)))
				of := Offer{ID: fmt.Sprint("o", o), ShopID: shops[r.IntN(4)], UnitPrice: &price, Stock: shop.StockIn}
				if r.IntN(3) > 0 {
					of.Shipping = ptr(step * int64(r.IntN(8)))
				}
				if r.IntN(10) == 0 {
					of.Stock = shop.StockUnknown
				}
				it.Offers = append(it.Offers, of)
			}
			in.Items = append(in.Items, it)
		}
		res, err := Compute(context.Background(), in)
		if err != nil || !res.Compare.Proven {
			t.Fatalf("seed %d: proven %v, error %v", seed, res.Compare.Proven, err)
		}
		want := oracle(in.Items, in.Rules, shops)
		if got := planScore(t, in.Items, in.Rules, res.Compare); got != want {
			t.Fatalf("seed %d: got %+v, want %+v\n%+v", seed, got, want, in)
		}
		if want.orders > 1 {
			branched++
		}
	}
	if branched < cases/4 {
		t.Errorf("only %d plans have several orders", branched)
	}
}
