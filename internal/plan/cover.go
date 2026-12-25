package plan

import (
	"cmp"
	"math"
	"slices"
)

// cover finds the cheapest set of items whose lines add up to at least a given
// amount. It is small enough here to be solved exactly almost every time.
type cover struct {
	items     []coverItem // cheapest value per unit of line first
	taken     []bool
	best      float64
	bestTaken []bool
	steps     int // left before giving up
}

type coverItem struct {
	value, line float64 // both above zero
	group       int32
}

const coverSteps = 2000

// reachWhole is reachLimit without the freedom to buy a fraction of an item, which
// gives a higher bound. The picks are left in s.left. It reports false if it gave
// up, or if an item has several options at the shop.
func (s *search) reachWhole(v *shopView, u []float64, limit float64) (float64, bool) {
	c := &s.cover
	c.items = c.items[:0]
	base, need := 0.0, limit
	for g := range v.groups {
		gr := &v.groups[g]
		if gr.hi-gr.lo != 1 {
			return 0, false
		}
		op := &v.options[gr.lo]
		value := op.cost - u[gr.item]
		if gr.forced || value <= 0 {
			base += value
			need -= op.line
			s.left.opt[g] = gr.lo
			continue
		}
		s.left.opt[g] = -1
		if op.line > 0 {
			c.items = append(c.items, coverItem{value, op.line, int32(g)})
		}
	}
	if need <= 0 {
		return base, true
	}
	slices.SortFunc(c.items, func(a, b coverItem) int {
		if d := cmp.Compare(a.value*b.line, b.value*a.line); d != 0 {
			return d
		}
		return cmp.Compare(a.group, b.group)
	})
	c.taken = slices.Grow(c.taken[:0], len(c.items))[:len(c.items)]
	clear(c.taken)
	c.best, c.steps = math.Inf(1), coverSteps
	c.search(0, need, 0)
	if c.steps < 0 || math.IsInf(c.best, 1) {
		return 0, false
	}
	for i, t := range c.bestTaken {
		if t {
			g := c.items[i].group
			s.left.opt[g] = v.groups[g].lo
		}
	}
	return base + c.best, true
}

// search decides on items k and up, with need still missing and value spent.
func (c *cover) search(k int, need, value float64) {
	if need <= 0 {
		if value < c.best {
			c.best = value
			c.bestTaken = append(c.bestTaken[:0], c.taken...)
		}
		return
	}
	if c.steps--; c.steps < 0 {
		return
	}
	// Filling up with the best items, the last one in part, cannot be beaten.
	bound, left := value, need
	for i := k; left > 0; i++ {
		if i == len(c.items) {
			return // the amount is out of reach
		}
		it := &c.items[i]
		if it.line >= left {
			bound += it.value * (left / it.line)
		} else {
			bound += it.value
		}
		left -= it.line
	}
	if bound >= c.best {
		return
	}
	c.taken[k] = true
	c.search(k+1, need-c.items[k].line, value+c.items[k].value)
	c.taken[k] = false
	c.search(k+1, need, value)
}
