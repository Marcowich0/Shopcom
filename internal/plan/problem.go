package plan

import (
	"math"
	"slices"
)

// problem is one optimisation: pick one option per item so that the packed cost
// (see scale) of all options and all orders is lowest.
//
// Every shop is described by modes. Mode 0 is "nothing is bought here". The others
// each have a fixed fee, and a condition on what is bought:
//
//   - Flat (a rule without a limit): one mode, no condition.
//   - Limit (a rule with a limit): mode 1 pays the fee; mode 2 pays nothing, and
//     needs a subtotal of at least the limit.
//   - Page (no rule): mode 1 pays DefaultShipping and holds only options that
//     state no shipping. Each distinct stated amount then has a mode, in
//     ascending order. It needs an option stating exactly that amount, and allows
//     options stating less or nothing.
//
// What a shop really charges is the lowest fee among the modes whose condition is
// met, so a cheapest choice of modes and options is a cheapest plan. That is what
// makes the bounds in search.go valid.
type problem struct {
	items   int
	shops   []shopData
	options []option // grouped by shop, then item
	byItem  [][]int32
	modeFee []int64 // packed, for all shops; see shopData.mode0
	step    int64   // every possible total is a multiple of this
	scale   scale

	// source maps an option to the offer it came from. target maps an offer of an
	// item to the option that stands in for it.
	source []int
	target [][]int32
}

type shopKind uint8

const (
	flatShop shopKind = iota
	limitShop
	pageShop
)

type shopData struct {
	kind   shopKind
	lo, hi int32 // options
	mode0  int32 // index of mode 0 in modeFee
	modes  int32 // number of modes, including mode 0
	limit  int64
	// byMode holds the options in ascending mode, for page shops.
	byMode []int32
}

// option is an offer that may be part of a cheapest plan.
type option struct {
	item, shop int32
	mode       int32 // for page shops: the mode of its stated shipping
	line       int64 // price for all units
	cost       int64 // packed
}

func newProblem(items []entry, rules map[string]Rule, sc scale) *problem {
	p := &problem{items: len(items), scale: sc}
	type raw struct {
		item, offer int
		line, cost  int64
		ship        int64 // stated shipping, or -1
		into        int   // the raw option that replaced it, or -1
		index       int32
	}
	byShop := map[string][]raw{}
	var ids []string
	for i := range items {
		for j, o := range items[i].offers {
			if _, ok := byShop[o.ShopID]; !ok {
				ids = append(ids, o.ShopID)
			}
			line := items[i].line(j)
			r := raw{item: i, offer: j, line: line, cost: line*sc.unit + uncertain(o), ship: -1, into: -1}
			if o.Shipping != nil {
				r.ship = *o.Shipping
			}
			byShop[o.ShopID] = append(byShop[o.ShopID], r)
		}
	}
	slices.Sort(ids)
	p.step = commonStep(items, rules, ids)
	p.byItem = make([][]int32, len(items))
	p.target = make([][]int32, len(items))
	for i := range items {
		p.target[i] = make([]int32, len(items[i].offers))
	}

	for s, id := range ids {
		raws := byShop[id] // ordered by item
		sh := shopData{kind: pageShop, lo: int32(len(p.options)), mode0: int32(len(p.modeFee))}
		rule, hasRule := rules[id]
		if hasRule {
			sh.kind = flatShop
			if rule.FreeFrom != nil {
				if rule.Fee == 0 || *rule.FreeFrom == 0 {
					rule.Fee = 0
				} else {
					sh.kind, sh.limit = limitShop, *rule.FreeFrom
				}
			}
		}

		// replaces reports whether b can always be swapped for a, the same item at
		// the same shop, without the total going up.
		replaces := func(a, b raw) bool {
			switch sh.kind {
			case flatShop:
				return a.cost <= b.cost
			case limitShop:
				// The swap can lose free shipping, which costs at most the fee.
				return a.cost <= b.cost && a.line == b.line || a.cost+rule.Fee*sc.unit <= b.cost
			default:
				sameOrLess := a.ship == b.ship || // the order's shipping cannot change
					a.ship == 0 || // it cannot rise
					a.ship > 0 && a.ship < b.ship ||
					// Without b, the order may end up with no stated shipping.
					a.ship < 0 && b.ship >= DefaultShipping
				return a.cost <= b.cost && sameOrLess
			}
		}
		for lo := 0; lo < len(raws); {
			hi := lo
			for hi < len(raws) && raws[hi].item == raws[lo].item {
				hi++
			}
			for b := lo; b < hi; b++ {
				for a := lo; a < hi; a++ {
					if a != b && raws[a].into < 0 && replaces(raws[a], raws[b]) {
						raws[b].into = a
						break
					}
				}
			}
			lo = hi
		}

		p.modeFee = append(p.modeFee, 0)
		var stated []int64
		switch sh.kind {
		case flatShop:
			p.modeFee = append(p.modeFee, rule.Fee*sc.unit+sc.order)
		case limitShop:
			p.modeFee = append(p.modeFee, rule.Fee*sc.unit+sc.order, sc.order)
		case pageShop:
			for _, r := range raws {
				if r.into < 0 && r.ship >= 0 {
					stated = append(stated, r.ship)
				}
			}
			slices.Sort(stated)
			stated = slices.Compact(stated)
			p.modeFee = append(p.modeFee, DefaultShipping*sc.unit+sc.order)
			for _, fee := range stated {
				p.modeFee = append(p.modeFee, fee*sc.unit+sc.order)
			}
		}
		sh.modes = int32(len(p.modeFee)) - sh.mode0

		for k := range raws {
			r := &raws[k]
			if r.into >= 0 {
				continue
			}
			r.index = int32(len(p.options))
			o := option{item: int32(r.item), shop: int32(s), mode: 1, line: r.line, cost: r.cost}
			if sh.kind == pageShop && r.ship >= 0 {
				at, _ := slices.BinarySearch(stated, r.ship)
				o.mode = int32(at) + 2
			}
			p.options = append(p.options, o)
			p.source = append(p.source, r.offer)
			p.byItem[r.item] = append(p.byItem[r.item], r.index)
		}
		for k := range raws {
			end := k
			for raws[end].into >= 0 {
				end = raws[end].into
			}
			p.target[raws[k].item][raws[k].offer] = raws[end].index
		}
		sh.hi = int32(len(p.options))
		if sh.kind == pageShop {
			for o := sh.lo; o < sh.hi; o++ {
				sh.byMode = append(sh.byMode, o)
			}
			slices.SortStableFunc(sh.byMode, func(a, b int32) int {
				return int(p.options[a].mode - p.options[b].mode)
			})
		}
		p.shops = append(p.shops, sh)
	}
	return p
}

// commonStep returns the largest amount that divides every price and every shipping
// fee. Prices are often whole kroner, and then so is every total, which lets the
// search skip plans that could only be better by a few øre.
func commonStep(items []entry, rules map[string]Rule, shops []string) int64 {
	var step int64
	include := func(v int64) {
		for v != 0 {
			step, v = v, step%v
		}
	}
	for i := range items {
		for j, o := range items[i].offers {
			include(items[i].line(j))
			if _, ok := rules[o.ShopID]; !ok && o.Shipping != nil {
				include(*o.Shipping)
			}
		}
	}
	for _, id := range shops {
		if rule, ok := rules[id]; ok {
			include(rule.Fee)
		} else {
			include(DefaultShipping)
		}
	}
	return max(step, 1)
}

// basket tracks the cost of a complete choice while options are swapped.
type basket struct {
	p        *problem
	choice   []int32
	subtotal []int64
	count    []int32
	modes    []int32 // options chosen per mode, for page shops
	ship     []int64 // packed shipping per shop
	cost     int64

	moves [][]int32 // the options to try per item
	// pull makes limit shops cheaper the closer they are to the limit, by this
	// much per unit of subtotal. It guides moves towards the limit, but the cost
	// is then too low. Without it, the cost is exact.
	pull []float64
}

func newBasket(p *problem) *basket {
	return &basket{
		p: p, choice: make([]int32, p.items), subtotal: make([]int64, len(p.shops)),
		count: make([]int32, len(p.shops)), modes: make([]int32, len(p.modeFee)),
		ship: make([]int64, len(p.shops)), moves: p.byItem,
	}
}

func (b *basket) set(choice []int32) {
	clear(b.subtotal)
	clear(b.count)
	clear(b.modes)
	clear(b.ship)
	b.cost = 0
	copy(b.choice, choice)
	for _, o := range choice {
		b.add(o)
	}
}

func (b *basket) copyFrom(c *basket) {
	copy(b.choice, c.choice)
	copy(b.subtotal, c.subtotal)
	copy(b.count, c.count)
	copy(b.modes, c.modes)
	copy(b.ship, c.ship)
	b.cost = c.cost
}

// shipping is the packed cost of having an order at shop s.
func (b *basket) shipping(s int32) int64 {
	if b.count[s] == 0 {
		return 0
	}
	sh := &b.p.shops[s]
	fees := b.p.modeFee[sh.mode0 : sh.mode0+sh.modes]
	switch sh.kind {
	case limitShop:
		if b.subtotal[s] >= sh.limit {
			return fees[2]
		}
		if b.pull != nil {
			if short := b.pull[s] * float64(sh.limit-b.subtotal[s]); short < float64(fees[1]-fees[2]) {
				return fees[2] + int64(short)
			}
		}
	case pageShop:
		for m := sh.modes - 1; m > 1; m-- {
			if b.modes[sh.mode0+m] > 0 {
				return fees[m]
			}
		}
	}
	return fees[1]
}

func (b *basket) add(o int32)    { b.change(o, 1) }
func (b *basket) remove(o int32) { b.change(o, -1) }

func (b *basket) change(o int32, sign int32) {
	op := &b.p.options[o]
	b.count[op.shop] += sign
	b.subtotal[op.shop] += int64(sign) * op.line
	b.modes[b.p.shops[op.shop].mode0+op.mode] += sign
	ship := b.shipping(op.shop)
	b.cost += ship - b.ship[op.shop] + int64(sign)*op.cost
	b.ship[op.shop] = ship
}

func (b *basket) swap(o int32) {
	item := b.p.options[o].item
	b.remove(b.choice[item])
	b.choice[item] = o
	b.add(o)
}

// improve moves items around as long as that lowers the cost. It finds good plans
// quickly but proves nothing. tmp is scratch space.
func (b *basket) improve(tmp *basket, stop func() bool) {
	for !stop() {
		before := b.cost
		b.moveSingles()
		for s := range b.p.shops {
			b.tryEmpty(tmp, int32(s))
			b.tryGather(tmp, int32(s))
		}
		if b.cost == before {
			b.exchange()
		}
		if b.cost >= before {
			return
		}
	}
}

func (b *basket) moveSingles() {
	for improved := true; improved; {
		improved = false
		for i := range b.moves {
			best, bestCost := b.choice[i], b.cost
			for _, o := range b.moves[i] {
				if b.swap(o); b.cost < bestCost {
					best, bestCost = o, b.cost
					improved = true
				}
			}
			b.swap(best)
		}
	}
}

// exchange swaps two items between their shops wherever that lowers the cost. It
// helps when shops are only just above their limits, so that no item can move alone.
func (b *basket) exchange() {
	p := b.p
	for i := range b.moves {
		for _, o := range b.moves[i] {
			from, to := &p.options[b.choice[i]], &p.options[o]
			if from.shop == to.shop {
				continue
			}
			for j := i + 1; j < p.items; j++ {
				old := &p.options[b.choice[j]]
				if old.shop != to.shop {
					continue
				}
				for _, q := range b.moves[j] {
					back := &p.options[q]
					// Shipping can fall by no more than what the two shops charge.
					if back.shop != from.shop ||
						to.cost+back.cost-from.cost-old.cost >= b.ship[from.shop]+b.ship[to.shop] {
						continue
					}
					before, oi, oj := b.cost, b.choice[i], b.choice[j]
					b.swap(o)
					b.swap(q)
					if b.cost < before {
						from, old = to, back
						break
					}
					b.swap(oi)
					b.swap(oj)
				}
				if from == to {
					break
				}
			}
		}
	}
}

// tryEmpty moves everything away from shop s, preferring shops already in use.
func (b *basket) tryEmpty(tmp *basket, s int32) {
	if b.count[s] == 0 {
		return
	}
	tmp.copyFrom(b)
	for i := range b.moves {
		if b.p.options[b.choice[i]].shop != s {
			continue
		}
		best, bestCost := int32(-1), int64(math.MaxInt64)
		for _, o := range b.moves[i] {
			if b.p.options[o].shop == s {
				continue
			}
			if tmp.swap(o); tmp.cost < bestCost {
				best, bestCost = o, tmp.cost
			}
		}
		if best < 0 {
			return
		}
		tmp.swap(best)
	}
	if tmp.moveSingles(); tmp.cost < b.cost {
		b.copyFrom(tmp)
	}
}

// tryGather moves items to shop s: first those that are cheaper there, then, if
// there is a limit to reach, those that cost least extra per krone of subtotal.
func (b *basket) tryGather(tmp *basket, s int32) {
	p := b.p
	sh := &p.shops[s]
	tmp.copyFrom(b)
	type extra struct {
		option int32
		rate   float64
	}
	var rest []extra
	for o := sh.lo; o < sh.hi; o++ {
		op := &p.options[o]
		cur := &p.options[tmp.choice[op.item]]
		gain := op.line
		if cur.shop == s {
			gain -= cur.line
		}
		if op.cost < cur.cost {
			tmp.swap(o)
		} else if gain > 0 {
			rest = append(rest, extra{o, float64(op.cost-cur.cost) / float64(gain)})
		}
	}
	if sh.kind == limitShop && tmp.subtotal[s] < sh.limit {
		slices.SortStableFunc(rest, func(a, b extra) int {
			switch {
			case a.rate < b.rate:
				return -1
			case a.rate > b.rate:
				return 1
			}
			return 0
		})
		for _, e := range rest {
			if tmp.subtotal[s] >= sh.limit {
				break
			}
			op := &p.options[e.option]
			if cur := &p.options[tmp.choice[op.item]]; cur.shop != s || cur.line < op.line {
				tmp.swap(e.option)
			}
		}
	}
	if tmp.cost < b.cost {
		b.copyFrom(tmp)
		return
	}
	if tmp.moveSingles(); tmp.cost < b.cost {
		b.copyFrom(tmp)
	}
}
