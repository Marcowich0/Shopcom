package plan

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// profile describes a family of large cases.
type profile struct {
	name         string
	items, shops int
	perItem      int     // offers per item, at different shops where possible
	spread       float64 // how much prices differ between shops
	low, high    int64   // unit price range
	rule         func(r *rand.Rand, s int) (Rule, bool)
	stated       func(r *rand.Rand) *int64
	round        int64 // prices are multiples of this
	later        int
}

func limits(low, high int64) func(*rand.Rand, int) (Rule, bool) {
	return func(r *rand.Rand, _ int) (Rule, bool) {
		return Rule{Fee: 2900 + 1000*int64(r.IntN(4)), FreeFrom: ptr(low + r.Int64N(high-low+1))}, true
	}
}

func noRules(*rand.Rand, int) (Rule, bool) { return Rule{}, false }

func nothingStated(*rand.Rand) *int64 { return nil }

var profiles = []profile{
	{name: "realistic", items: 20, shops: 5, perItem: 4, spread: 0.15, low: 2000, high: 100000, round: 100,
		rule: func(r *rand.Rand, s int) (Rule, bool) {
			if s%2 == 0 {
				return Rule{Fee: 3900, FreeFrom: ptr(50000)}, true
			}
			return Rule{}, false
		},
		stated: func(r *rand.Rand) *int64 { return ptr([]int64{2900, 3900, 4900}[r.IntN(3)]) }},
	{name: "limits", items: 60, shops: 8, perItem: 8, spread: 0.10, low: 2000, high: 30000, round: 100,
		rule: limits(50000, 150000), stated: nothingStated},
	{name: "limits few offers", items: 60, shops: 8, perItem: 4, spread: 0.10, low: 2000, high: 30000, round: 100,
		rule: limits(50000, 150000), stated: nothingStated},
	{name: "high limits, close prices", items: 60, shops: 8, perItem: 8, spread: 0.03, low: 2000, high: 10000, round: 1,
		rule: limits(60000, 200000), stated: nothingStated},
	{name: "cheap items, wide spread", items: 60, shops: 8, perItem: 8, spread: 0.6, low: 500, high: 8000, round: 1,
		rule: limits(20000, 60000), stated: nothingStated},
	{name: "limits just within reach", items: 40, shops: 8, perItem: 8, spread: 0.4, low: 3000, high: 6000, round: 1,
		rule: limits(29900, 49900), stated: nothingStated},
	{name: "same price everywhere", items: 60, shops: 8, perItem: 8, spread: 0, low: 1000, high: 20000, round: 100,
		rule: limits(50000, 100000), stated: nothingStated},
	{name: "page shipping", items: 60, shops: 8, perItem: 8, spread: 0.3, low: 1000, high: 20000, round: 1, rule: noRules,
		stated: func(r *rand.Rand) *int64 {
			if r.IntN(4) == 0 {
				return nil
			}
			return ptr(100 * int64(r.IntN(100)))
		}},
	{name: "two offers per shop", items: 60, shops: 6, perItem: 12, spread: 0.2, low: 1000, high: 20000, round: 1,
		rule: limits(40000, 100000), stated: nothingStated},
	{name: "large", items: 120, shops: 12, perItem: 8, spread: 0.10, low: 2000, high: 30000, round: 100,
		rule: limits(50000, 150000), stated: nothingStated},
	{name: "many tips", items: 30, shops: 6, perItem: 6, spread: 0.15, low: 1000, high: 20000, round: 100,
		rule: limits(30000, 80000), stated: nothingStated, later: 60},
}

func (p profile) input(seed uint64) Input {
	r := rand.New(rand.NewPCG(seed, 3))
	in := Input{Rules: map[string]Rule{}}
	for s := range p.shops {
		if rule, ok := p.rule(r, s); ok {
			in.Rules[fmt.Sprint("shop", s)] = rule
		}
	}
	for i := range p.items + p.later {
		it := Item{ID: fmt.Sprintf("item%03d", i), Quantity: 1, Priority: Now, Group: shop.GroupCompare}
		if i >= p.items {
			it.Priority = Later
		}
		base := float64(p.low + r.Int64N(p.high-p.low+1))
		order := r.Perm(p.shops)
		for o := range p.perItem {
			price := int64(base*(1+p.spread*r.Float64()))/p.round*p.round + p.round
			it.Offers = append(it.Offers, Offer{
				ID: fmt.Sprint("offer", o), ShopID: fmt.Sprint("shop", order[o%p.shops]),
				UnitPrice: &price, Stock: shop.StockIn, Shipping: p.stated(r),
			})
		}
		in.Items = append(in.Items, it)
	}
	return in
}

func BenchmarkCompute(b *testing.B) {
	for _, p := range profiles {
		b.Run(p.name, func(b *testing.B) {
			inputs := make([]Input, 20)
			for i := range inputs {
				inputs[i] = p.input(uint64(i))
			}
			var worst time.Duration
			unproven := 0
			b.ResetTimer()
			for i := range b.N {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				start := time.Now()
				res, err := Compute(ctx, inputs[i%len(inputs)])
				worst = max(worst, time.Since(start))
				cancel()
				if err != nil {
					b.Fatal(err)
				}
				if !res.Compare.Proven || !res.Complete {
					unproven++
				}
			}
			b.ReportMetric(float64(worst.Milliseconds()), "worst-ms")
			b.ReportMetric(float64(unproven), "unproven")
		})
	}
}
