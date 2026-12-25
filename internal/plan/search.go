package plan

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
)

// The search is branch and bound. Each node allows some modes and options, and the
// two branches below it split what is allowed in two, so nothing is ever lost.
//
// The lower bound for a node is a Lagrangian relaxation. Every item gets a price,
// and each shop on its own picks the mode and options that save the most compared
// with those prices, without caring whether another shop picks the same item. For
// any prices at all, the sum of the prices plus the shops' results is at most the
// cost of the cheapest real plan. The prices are then adjusted to push the bound up:
// raised for items nobody picked, lowered for items picked more than once. At first a
// shop with a free shipping limit may pick a fraction of an item to reach it, because
// that is quick to work out. Then the prices are adjusted further with whole items,
// which brings the bound very close to the real cost.
//
// A node is dropped only when its bound shows that it holds nothing cheaper than
// the best plan so far. The same argument, applied to a single mode or option,
// removes it from the node. When the search ends, the best plan is the cheapest.

const (
	noCutoff int64 = math.MaxInt64 / 2

	rootRounds  = 300 // price adjustments at the first node
	childRounds = 30  // and at the others, which start from good prices

	firstShake = 24   // nodes searched before trying random changes
	shakes     = 100  // random changes in a row without finding a better plan
	polishes   = 10   // the same, when a node is first settled
	maxWaiting = 4096 // nodes put aside, to limit memory
)

// solution is what solve found: one offer index per entry, or nil when there is no
// plan below the cutoff. The prices are good starting prices for a similar problem.
type solution struct {
	choice []int
	proven bool
	prices []float64
}

// solve finds the cheapest way to buy items. The starts are known plans to begin
// from. Only plans with a cost, packed with sc, below cutoff are considered. If the context
// ends, the result is the best plan found, with proven set to false.
func (pl *planner) solve(items []entry, sc scale, starts [][]int, cutoff int64, prices []float64) solution {
	if len(items) == 0 {
		return solution{proven: true}
	}
	p := newProblem(items, pl.rules, sc)
	s := newSearch(p, cutoff, func() bool { return pl.ctx.Err() != nil })

	first := make([]int32, p.items)
	try := func() {
		s.basket.set(first)
		s.record(s.basket) // before improving, so that there always is a plan
		s.basket.improve(s.scratch, s.stop)
		s.record(s.basket)
	}
	for _, start := range starts {
		for i, o := range start {
			first[i] = p.target[i][o]
		}
		try()
	}
	if cutoff == noCutoff {
		for i, opts := range p.byItem {
			first[i] = opts[0]
			for _, o := range opts {
				if p.options[o].cost < p.options[first[i]].cost {
					first[i] = o
				}
			}
		}
		try()
	}

	if s.warm = prices != nil; !s.warm {
		// Spread the shipping of the best plan over its items.
		s.basket.set(s.best)
		prices = make([]float64, p.items)
		for i, o := range s.best {
			op := &p.options[o]
			prices[i] = float64(op.cost) +
				float64(s.basket.shipping(op.shop))*(float64(op.line)+1)/float64(s.basket.subtotal[op.shop]+int64(s.basket.count[op.shop]))
		}
	}
	root := s.fullNode()
	s.rootPrices = slices.Clone(prices)
	s.visit(root, prices, 0, false)
	s.finish()

	sol := solution{proven: !s.stopped, prices: s.rootPrices}
	if s.best != nil {
		sol.choice = make([]int, p.items)
		for i, o := range s.best {
			sol.choice[i] = p.source[o]
		}
	}
	return sol
}

// node is a part of the search space: the modes and options still allowed.
type node struct {
	mode   []bool
	option []bool
}

// waitingNode is a node with one mode left for each shop.
type waitingNode struct {
	node   node
	prices []float64
	bound  float64
}

type search struct {
	p          *problem
	limit      int64 // only plans cheaper than this are of interest
	target     int64 // the highest cost below limit that the current node could have
	leastTie   int64 // lowest order and uncertainty part of a cost in the current node
	best       []int32
	stopped    bool
	nodes      int
	rootPrices []float64
	warm       bool // the first prices come from a similar problem
	waiting    []waitingNode
	nextShake  int // number of nodes at which to call shake
	random     *rand.Rand
	ctxDone    func() bool

	basket, scratch *basket
	guided          *basket // for polish
	rounded         []int32

	// What follows is scratch space for one node.
	home      []int32 // the shop an item can only be bought at, or -1
	view      []shopView
	usage     []float64 // how much of each item the shops picked
	modeValue []float64 // result of each shop per mode, at the last prices
	modeFree  []float64 // the same without the mode's condition, for page shops
	shopValue []float64
	rate      []float64 // per limit shop: value of a unit of subtotal in mode 2
	chosen    []int32   // the mode each shop picked
	low       []float64 // per item, while going through one page shop
	picks     []pick
	modeAvg   []float64 // how often each mode and option was picked lately
	optionAvg []float64
	whole     bool      // limit shops must pick whole items
	wholeOK   []bool    // per limit shop: whether that worked out
	relaxed   []float64 // per limit shop: value of mode 2 with fractions
	cover     cover
	left      picked
	right     picked
	middle    picked
	pool      []node
}

// shopView is a shop with only the options a node allows.
type shopView struct {
	shop    int32
	options []viewOption // by item, or by mode for page shops
	groups  []viewGroup  // options per item, not for page shops
	forced  int          // items that must be bought here
	size    float64      // sums used to bound rounding errors
	lines   float64
}

type viewOption struct {
	cost, line float64
	item, id   int32
	mode       int32
}

type viewGroup struct {
	lo, hi int32
	item   int32
	forced bool
}

type pick struct {
	option int32
	item   int32
	weight float64
}

// picked is what a limit shop picks at one rate: at most one option per group.
type picked struct {
	saved float64 // sum of cost minus price
	lines float64
	opt   []int32 // index into shopView.options, or -1
}

func newSearch(p *problem, cutoff int64, done func() bool) *search {
	s := &search{
		p: p, limit: cutoff, ctxDone: done,
		nextShake: firstShake, random: rand.New(rand.NewPCG(1, 2)),
		basket: newBasket(p), scratch: newBasket(p), guided: newBasket(p),
		rounded:   make([]int32, p.items),
		home:      make([]int32, p.items),
		view:      make([]shopView, len(p.shops)),
		usage:     make([]float64, p.items),
		modeValue: make([]float64, len(p.modeFee)),
		modeFree:  make([]float64, len(p.modeFee)),
		shopValue: make([]float64, len(p.shops)),
		rate:      make([]float64, len(p.shops)),
		wholeOK:   make([]bool, len(p.shops)),
		relaxed:   make([]float64, len(p.shops)),
		chosen:    make([]int32, len(p.shops)),
		low:       make([]float64, p.items),
		modeAvg:   make([]float64, len(p.modeFee)),
		optionAvg: make([]float64, len(p.options)),
	}
	for _, x := range []*picked{&s.left, &s.right, &s.middle} {
		x.opt = make([]int32, p.items)
	}
	return s
}

// stop reports whether time has run out, and remembers it.
func (s *search) stop() bool {
	if !s.stopped && s.ctxDone() {
		s.stopped = true
	}
	return s.stopped
}

// record keeps b if it is the best plan so far.
func (s *search) record(b *basket) {
	if b.cost < s.limit {
		s.limit = b.cost
		s.best = append(s.best[:0], b.choice...)
		s.setTarget()
	}
}

// setTarget works out target from limit, step and leastTie.
func (s *search) setTarget() {
	unit, step := s.p.scale.unit, s.p.step
	s.target = s.limit - 1
	total := s.target / unit / step * step
	if total*unit+s.leastTie > s.target {
		total -= step
	}
	s.target = min(s.target, total*unit+unit-1)
}

func (s *search) fullNode() node {
	n := s.newNode()
	for i := range n.mode {
		n.mode[i] = true
	}
	for i := range n.option {
		n.option[i] = true
	}
	return n
}

func (s *search) newNode() node {
	if k := len(s.pool); k > 0 {
		n := s.pool[k-1]
		s.pool = s.pool[:k-1]
		return n
	}
	return node{mode: make([]bool, len(s.p.modeFee)), option: make([]bool, len(s.p.options))}
}

func (s *search) clone(n node) node {
	c := s.newNode()
	copy(c.mode, n.mode)
	copy(c.option, n.option)
	return c
}

// visit searches n, which it may change. The prices are only read. Settled says
// whether an earlier node already had only one mode left for each shop.
func (s *search) visit(n node, prices []float64, depth int, settled bool) {
	defer func() { s.pool = append(s.pool, n) }()
	u := slices.Clone(prices)
	for ; ; depth++ {
		if s.stop() {
			return
		}
		s.nodes++
		if !s.tighten(n) || s.solved(n) {
			return
		}
		if s.bound(n, u, depth) {
			return
		}
		s.round(n, depth)
		if depth == 0 && !s.warm || !settled && s.settled(n) {
			s.polish(polishes)
		}
		lb, removed := s.removeHopeless(n, u)
		if depth == 0 {
			copy(s.rootPrices, u)
			s.keepMoves(n)
		}
		if s.nodes >= s.nextShake {
			s.nextShake = s.nodes * 4
			s.shake()
			s.polish(shakes)
		}
		if removed && (!s.tighten(n) || s.solved(n)) {
			return
		}
		if !settled && len(s.waiting) < maxWaiting && s.settled(n) {
			s.waiting = append(s.waiting, waitingNode{s.clone(n), u, lb})
			return
		}
		first := s.clone(n)
		s.branch(first, n)
		s.visit(first, u, depth+1, settled)
	}
}

// finish searches the nodes that visit put aside, the most promising first. By then
// polish has started from most of them, so the best plan is likely to be known.
func (s *search) finish() {
	slices.SortStableFunc(s.waiting, func(a, b waitingNode) int { return cmp.Compare(a.bound, b.bound) })
	for _, w := range s.waiting {
		s.visit(w.node, w.prices, 1, true)
	}
}

// tighten removes modes and options that cannot be used given the rest, and notes
// which items are bound to one shop. It returns false when no plan is left.
func (s *search) tighten(n node) bool {
	p := s.p
	for changed := true; changed; {
		changed = false
		for i, opts := range p.byItem {
			s.home[i] = -1
			for _, o := range opts {
				if !n.option[o] {
					continue
				}
				switch sh := p.options[o].shop; s.home[i] {
				case -1:
					s.home[i] = sh
				case sh:
				default:
					s.home[i] = -2
				}
			}
			switch s.home[i] {
			case -1:
				return false
			case -2:
				s.home[i] = -1
			default:
				if closed := &n.mode[p.shops[s.home[i]].mode0]; *closed {
					*closed, changed = false, true
				}
			}
		}
		for si := range p.shops {
			sh := &p.shops[si]
			modes := n.mode[sh.mode0 : sh.mode0+sh.modes]
			highest := int32(0)
			for m := sh.modes - 1; m > 0; m-- {
				if modes[m] {
					highest = m
					break
				}
			}
			if highest == 0 && !modes[0] {
				return false
			}
			if sh.kind == pageShop {
				// A mode needs an option that states its amount, and an option
				// needs a mode that is at least as high.
				offered := int32(0) // the last mode seen with an option
				for _, o := range sh.byMode {
					if !n.option[o] {
						continue
					}
					m := p.options[o].mode
					if m > highest {
						n.option[o], changed = false, true
						continue
					}
					for k := offered + 1; k < m; k++ {
						if modes[k] {
							modes[k], changed = false, true
						}
					}
					offered = max(offered, m)
				}
				for k := offered + 1; k < sh.modes; k++ {
					if modes[k] {
						modes[k], changed = false, true
					}
				}
				continue
			}
			var reach, most int64 // the highest possible subtotal
			last := int32(-1)
			for o := sh.lo; o < sh.hi; o++ {
				if !n.option[o] {
					continue
				}
				if highest == 0 {
					n.option[o], changed = false, true
					continue
				}
				if op := &p.options[o]; op.item != last {
					reach += most
					last, most = op.item, op.line
				} else {
					most = max(most, op.line)
				}
			}
			reach += most
			if last < 0 && highest > 0 {
				for m := int32(1); m < sh.modes; m++ {
					modes[m] = false
				}
				changed = true
			} else if sh.kind == limitShop && modes[2] && reach < sh.limit {
				modes[2], changed = false, true
			}
		}
	}
	return true
}

// solved handles nodes that need no price adjustments: those with one plan left,
// and those where even ignoring every condition cannot beat the best plan.
func (s *search) solved(n node) bool {
	p := s.p
	var least, tie int64
	single := true
	for i, opts := range p.byItem {
		count := 0
		best, leastUncertain := int64(math.MaxInt64), int64(math.MaxInt64)
		for _, o := range opts {
			if n.option[o] {
				count++
				leastUncertain = min(leastUncertain, p.options[o].cost%p.scale.unit)
				if c := p.options[o].cost; c < best {
					best = c
					s.rounded[i] = o
				}
			}
		}
		single = single && count == 1
		least += best
		tie += leastUncertain
	}
	for si := range p.shops {
		sh := &p.shops[si]
		fee := int64(math.MaxInt64)
		for m := sh.mode0; m < sh.mode0+sh.modes; m++ {
			if n.mode[m] {
				fee = min(fee, p.modeFee[m])
			}
		}
		least += fee
		if !n.mode[sh.mode0] {
			tie += p.scale.order
		}
	}
	s.leastTie = tie
	s.setTarget()
	if least > s.target {
		return true
	}
	s.basket.set(s.rounded)
	s.record(s.basket)
	return single || least > s.target
}

// buildView collects the options n allows.
func (s *search) buildView(n node) {
	p := s.p
	for si := range p.shops {
		sh := &p.shops[si]
		v := &s.view[si]
		v.shop = int32(si)
		v.options, v.groups = v.options[:0], v.groups[:0]
		v.forced, v.lines = 0, 0
		v.size = float64(slices.Max(p.modeFee[sh.mode0 : sh.mode0+sh.modes]))
		add := func(o int32) {
			op := &p.options[o]
			v.options = append(v.options, viewOption{
				cost: float64(op.cost), line: float64(op.line), item: op.item, id: o, mode: op.mode,
			})
			v.size += float64(op.cost)
			v.lines += float64(op.line)
		}
		if sh.kind == pageShop {
			for _, o := range sh.byMode {
				if n.option[o] {
					add(o)
				}
			}
			for _, h := range s.home {
				if h == int32(si) {
					v.forced++
				}
			}
			continue
		}
		for o := sh.lo; o < sh.hi; o++ {
			if !n.option[o] {
				continue
			}
			item := p.options[o].item
			if k := len(v.groups); k == 0 || v.groups[k-1].item != item {
				at := int32(len(v.options))
				v.groups = append(v.groups, viewGroup{lo: at, hi: at, item: item, forced: s.home[item] == int32(si)})
			}
			add(o)
			v.groups[len(v.groups)-1].hi++
		}
	}
}

// bound adjusts u to raise the lower bound of n. It returns true when the bound
// shows that n holds nothing better than the best plan so far. Otherwise u holds
// the best prices seen.
func (s *search) bound(n node, u []float64, depth int) bool {
	s.buildView(n)
	rounds, step := childRounds, 1.0
	if depth == 0 && !s.warm {
		rounds, step = rootRounds, 1.5
	}
	s.whole = false
	if s.tooManyLimits(n, u) || s.adjust(n, u, rounds, step) {
		return true
	}
	for si := range s.p.shops {
		sh := &s.p.shops[si]
		if sh.kind == limitShop && n.mode[sh.mode0+2] {
			s.whole = true
			return s.adjust(n, u, rounds/2, 0.3)
		}
	}
	return false
}

// tooManyLimits tries the bound with all prices moved towards zero together.
// Reaching several free shipping limits can take more than the items are worth, and
// adjusting prices one by one is slow to show it. It returns true when the bound
// shows that n holds nothing better than the best plan so far.
func (s *search) tooManyLimits(n node, u []float64) bool {
	at := func(x []float64) (float64, bool) {
		lb, slack := s.evaluate(n, x)
		return lb, s.beaten(lb - slack)
	}
	best, beaten := at(u)
	if beaten {
		return true
	}
	scaled := make([]float64, len(u))
	for cut := 0.01; ; cut = min(1, cut*3) {
		for i := range u {
			scaled[i] = u[i] * (1 - cut)
		}
		lb, beaten := at(scaled)
		if beaten {
			return true
		}
		if lb <= best || cut == 1 {
			return false
		}
		best = lb
	}
}

// adjust does the work for bound, with either fractions or whole items.
func (s *search) adjust(n node, u []float64, rounds int, step float64) bool {
	clear(s.modeAvg)
	clear(s.optionAvg)
	best := math.Inf(-1)
	bestU := slices.Clone(u)
	direction := make([]float64, len(u))
	since := 0
	keep := 0.0 // weight of the past in the averages
	for r := 0; r < rounds; r++ {
		if r%16 == 15 && s.stop() {
			break
		}
		lb, slack := s.evaluate(n, u)
		if s.beaten(lb - slack) {
			return true
		}
		if lb > best {
			if lb > best+math.Abs(best)*1e-7 {
				since = 0
			}
			best = lb
			copy(bestU, u)
		} else {
			since++
		}
		if since >= 8 {
			since = 0
			step /= 2
			copy(u, bestU)
			clear(direction)
			if step < 1e-3 {
				break
			}
			continue
		}
		for i := range s.modeAvg {
			s.modeAvg[i] *= keep
		}
		for i := range s.optionAvg {
			s.optionAvg[i] *= keep
		}
		for si, m := range s.chosen {
			s.modeAvg[s.p.shops[si].mode0+m] += 1 - keep
		}
		for _, k := range s.picks {
			s.optionAvg[k.option] += (1 - keep) * k.weight
		}
		keep = 0.85

		norm := 0.0
		for i := range u {
			direction[i] = 1 - s.usage[i] + 0.6*direction[i]
			norm += direction[i] * direction[i]
		}
		if norm < 1e-12 {
			break // every item is picked exactly once: no better prices exist
		}
		gap := math.Max(float64(s.limit)-lb, float64(s.p.scale.unit))
		t := step * gap / norm
		for i := range u {
			u[i] += t * direction[i]
		}
	}
	copy(u, bestU)
	return false
}

// beaten reports whether a part of the current node with lower bound lb cannot hold
// a plan cheaper than s.limit.
func (s *search) beaten(lb float64) bool { return lb > float64(s.target) }

// evaluate returns the lower bound for prices u, and how much of it could be due to
// rounding. It fills in usage, picks, chosen, shopValue, modeValue and rate.
func (s *search) evaluate(n node, u []float64) (lb, slack float64) {
	clear(s.usage)
	s.picks = s.picks[:0]
	size, terms := 0.0, 16
	for _, x := range u {
		lb += x
		size += math.Abs(x)
	}
	for si := range s.view {
		v := &s.view[si]
		sh := &s.p.shops[si]
		terms += len(v.options) + 1
		size += v.size
		for i := range v.options {
			size += math.Abs(u[v.options[i].item])
		}
		values := s.modeValue[sh.mode0 : sh.mode0+sh.modes]
		allowed := n.mode[sh.mode0 : sh.mode0+sh.modes]
		fees := s.p.modeFee[sh.mode0 : sh.mode0+sh.modes]
		for m := range values {
			values[m] = math.Inf(1)
		}
		if allowed[0] {
			values[0] = 0
		}
		if sh.kind == pageShop {
			s.pageModes(v, u, values, s.modeFree[sh.mode0:sh.mode0+sh.modes], allowed, fees)
		} else {
			if allowed[1] {
				s.pickAt(v, u, 0, &s.left)
				values[1] = float64(fees[1]) + s.left.saved
			}
			if sh.kind == limitShop && allowed[2] {
				values[2] = float64(fees[2]) + s.reachLimit(v, u, float64(sh.limit))
				s.relaxed[si], s.wholeOK[si] = values[2], false
				if s.whole && s.rate[si] > 0 {
					value, ok := s.reachWhole(v, u, float64(sh.limit))
					if s.wholeOK[si] = ok; ok {
						values[2] = max(values[2], float64(fees[2])+value)
					}
				}
				size += s.rate[si] * (float64(sh.limit) + v.lines)
			}
		}
		m := 0
		for k := range values {
			if values[k] < values[m] {
				m = k
			}
		}
		s.chosen[si] = int32(m)
		s.shopValue[si] = values[m]
		lb += values[m]
		if m == 0 {
			continue
		}
		switch {
		case sh.kind == pageShop:
			s.pickPage(v, u, int32(m))
		case m == 1:
			s.pickAt(v, u, 0, &s.left)
			s.take(v, &s.left, 1)
		case s.wholeOK[si]:
			s.take(v, &s.left, 1)
		default:
			// The mix of picks that meets the limit exactly.
			s.reachLimit(v, u, float64(sh.limit))
			w := 0.0
			if s.right.lines > s.left.lines {
				w = (float64(sh.limit) - s.left.lines) / (s.right.lines - s.left.lines)
				w = min(1, max(0, w))
			}
			s.take(v, &s.left, 1-w)
			s.take(v, &s.right, w)
		}
	}
	for _, k := range s.picks {
		s.usage[k.item] += k.weight
	}
	// Each addition is off by at most half a unit in the last place of a partial
	// sum, which is never above size. This allows many times that.
	return lb, size * float64(terms) * 0x1p-50
}

func (s *search) take(v *shopView, x *picked, weight float64) {
	if weight <= 0 {
		return
	}
	for g := range v.groups {
		if o := x.opt[g]; o >= 0 {
			s.picks = append(s.picks, pick{v.options[o].id, v.options[o].item, weight})
		}
	}
}

// pickAt picks for each item in a flat or limit shop the option that saves the
// most, when each unit of subtotal is worth rate.
func (s *search) pickAt(v *shopView, u []float64, rate float64, out *picked) {
	out.saved, out.lines = 0, 0
	for g := range v.groups {
		gr := &v.groups[g]
		bestValue := 0.0
		if gr.forced {
			bestValue = math.Inf(1)
		}
		best := int32(-1)
		price := u[gr.item]
		for o := gr.lo; o < gr.hi; o++ {
			op := &v.options[o]
			if value := op.cost - price - rate*op.line; value < bestValue {
				best, bestValue = o, value
			}
		}
		out.opt[g] = best
		if best >= 0 {
			out.saved += v.options[best].cost - price
			out.lines += v.options[best].line
		}
	}
}

// reachLimit bounds the best result for a shop whose subtotal must reach limit. For
// any rate of zero or more, (what pickAt saves at that rate) + rate*(limit - its
// subtotal) is a valid lower bound. This finds the rate that gives the highest one.
// On return, left and right are the picks just below and above the limit.
func (s *search) reachLimit(v *shopView, u []float64, limit float64) float64 {
	s.rate[v.shop] = 0
	s.pickAt(v, u, 0, &s.left)
	if s.left.lines >= limit {
		s.right.lines = 0
		return s.left.saved
	}
	// The other end: every item at its highest price.
	s.right.saved, s.right.lines = 0, 0
	for g := range v.groups {
		gr := &v.groups[g]
		best := gr.lo
		for o := gr.lo + 1; o < gr.hi; o++ {
			a, b := &v.options[o], &v.options[best]
			if a.line > b.line || a.line == b.line && a.cost < b.cost {
				best = o
			}
		}
		s.right.opt[g] = best
		s.right.saved += v.options[best].cost - u[gr.item]
		s.right.lines += v.options[best].line
	}
	value := s.left.saved // the bound at rate zero is higher still
	for range 40 {
		width := s.right.lines - s.left.lines
		if width <= 0 {
			break
		}
		rate := max(0, (s.right.saved-s.left.saved)/width)
		line := s.left.saved + rate*(limit-s.left.lines)
		s.pickAt(v, u, rate, &s.middle)
		at := s.middle.saved + rate*(limit-s.middle.lines)
		if at > value {
			value = at
			s.rate[v.shop] = rate
		}
		if at >= line-1e-9*math.Abs(line) || s.middle.lines == s.left.lines || s.middle.lines == s.right.lines {
			break
		}
		if s.middle.lines >= limit {
			s.right, s.middle = s.middle, s.right
		} else {
			s.left, s.middle = s.middle, s.left
		}
	}
	return value
}

// pageModes works out the result of every mode of a page shop in one pass, with the
// options in ascending mode.
func (s *search) pageModes(v *shopView, u, values, free []float64, allowed []bool, fees []int64) {
	sum := 0.0
	missing := v.forced // forced items without an option so far
	for i := range v.options {
		s.low[v.options[i].item] = s.nothing(v, v.options[i].item)
	}
	for lo := 0; lo < len(v.options); {
		m := v.options[lo].mode
		hi := lo
		for ; hi < len(v.options) && v.options[hi].mode == m; hi++ {
			op := &v.options[hi]
			value := op.cost - u[op.item]
			if low := s.low[op.item]; value < low {
				if math.IsInf(low, 1) {
					missing--
					sum += value
				} else {
					sum += value - low
				}
				s.low[op.item] = value
			}
		}
		if allowed[m] && missing == 0 {
			// At least one option must state this mode's amount.
			extra := 0.0
			if m > 1 {
				extra = math.Inf(1)
				for i := lo; i < hi; i++ {
					op := &v.options[i]
					extra = min(extra, op.cost-u[op.item]-s.low[op.item])
				}
			}
			free[m] = float64(fees[m]) + sum
			values[m] = free[m] + extra
		}
		lo = hi
	}
}

// nothing is the value of not picking an item, which forced items do not allow.
func (s *search) nothing(v *shopView, item int32) float64 {
	if s.home[item] == v.shop {
		return math.Inf(1)
	}
	return 0
}

// pickPage lists the picks behind the value pageModes gave mode m.
func (s *search) pickPage(v *shopView, u []float64, m int32) {
	for i := range v.options {
		s.low[v.options[i].item] = s.nothing(v, v.options[i].item)
	}
	end := len(v.options)
	for i := range v.options {
		op := &v.options[i]
		if op.mode > m {
			end = i
			break
		}
		s.low[op.item] = min(s.low[op.item], op.cost-u[op.item])
	}
	must, extra := -1, math.Inf(1)
	if m > 1 {
		for i := end - 1; i >= 0 && v.options[i].mode == m; i-- {
			op := &v.options[i]
			if e := op.cost - u[op.item] - s.low[op.item]; e < extra {
				must, extra = i, e
			}
		}
		op := &v.options[must]
		s.picks = append(s.picks, pick{op.id, op.item, 1})
		s.low[op.item] = math.Inf(-1)
	}
	for i := range v.options[:end] {
		op := &v.options[i]
		value := op.cost - u[op.item]
		if value == s.low[op.item] {
			s.picks = append(s.picks, pick{op.id, op.item, 1})
			s.low[op.item] = math.Inf(-1) // once per item
		}
	}
}

// removeHopeless drops the modes and options of n that the bound at prices u shows
// cannot be part of a plan better than the best one, and returns that bound. It must
// follow a call to bound with the same u.
func (s *search) removeHopeless(n node, u []float64) (lb float64, removed bool) {
	lb, slack := s.evaluate(n, u)
	lb -= slack
	for si := range s.view {
		v := &s.view[si]
		sh := &s.p.shops[si]
		values := s.modeValue[sh.mode0 : sh.mode0+sh.modes]
		allowed := n.mode[sh.mode0 : sh.mode0+sh.modes]
		rest := lb - s.shopValue[si] // the bound without this shop
		for m := range values {
			if allowed[m] && s.beaten(rest+values[m]) {
				allowed[m] = false
				removed = true
			}
		}
		// Forcing an option in raises the shop's result by what it costs above its
		// price, or by nothing if it would be picked anyway.
		above := func(value float64, item int32) float64 {
			if s.home[item] == v.shop {
				return 0
			}
			return max(0, value)
		}
		if sh.kind == pageShop {
			// An option needs a mode at least as high as its own. In its own mode
			// it can be the one that meets the condition, so what that costs must
			// not be counted twice.
			free := s.modeFree[sh.mode0 : sh.mode0+sh.modes]
			higher := math.Inf(1)
			m := sh.modes - 1
			for i := len(v.options) - 1; i >= 0; i-- {
				op := &v.options[i]
				for ; m > op.mode; m-- {
					higher = min(higher, values[m])
				}
				extra := above(op.cost-u[op.item], op.item)
				own := values[m]
				if allowed[m] {
					own = max(own, free[m]+extra)
				}
				if s.beaten(rest + min(own, higher+extra)) {
					n.option[op.id] = false
					removed = true
				}
			}
			continue
		}
		for i := range v.options {
			op := &v.options[i]
			with := values[1] + above(op.cost-u[op.item], op.item)
			if sh.kind == limitShop {
				extra := above(op.cost-u[op.item]-s.rate[si]*op.line, op.item)
				with = min(with, max(values[2], s.relaxed[si]+extra))
			}
			if s.beaten(rest + with) {
				n.option[op.id] = false
				removed = true
			}
		}
	}
	return lb, removed
}

// round turns the averaged picks into a real plan and records it if it is better.
// Improving that plan takes longer than the rest of a node, so most nodes skip it.
func (s *search) round(n node, depth int) {
	p := s.p
	for i, opts := range p.byItem {
		best := int32(-1)
		for _, o := range opts {
			if n.option[o] && (best < 0 || s.optionAvg[o] > s.optionAvg[best]) {
				best = o
			}
		}
		s.rounded[i] = best
	}
	s.basket.set(s.rounded)
	if depth < 4 || s.nodes%32 == 0 {
		s.basket.improve(s.scratch, s.stop)
	}
	s.record(s.basket)
}

// settled reports whether n leaves only one mode for each shop.
func (s *search) settled(n node) bool {
	for si := range s.p.shops {
		sh := &s.p.shops[si]
		count := 0
		for m := sh.mode0; m < sh.mode0+sh.modes; m++ {
			if n.mode[m] {
				count++
			}
		}
		if count > 1 {
			return false
		}
	}
	return true
}

// keepMoves limits the local search to the options n allows.
func (s *search) keepMoves(n node) {
	moves := make([][]int32, s.p.items)
	for i, opts := range s.p.byItem {
		for _, o := range opts {
			if n.option[o] {
				moves[i] = append(moves[i], o)
			}
		}
		if moves[i] == nil {
			return
		}
	}
	s.basket.moves, s.scratch.moves, s.guided.moves = moves, moves, moves
}

// polish looks for a better plan close to s.rounded, the rounded picks of the
// current node. Those often miss a free shipping limit by a little. Moving one item
// then changes nothing, so the moves are guided by how much is missing.
func (s *search) polish(tries int) {
	if !slices.ContainsFunc(s.p.shops, func(sh shopData) bool { return sh.kind == limitShop }) {
		return
	}
	g, r := s.guided, s.random
	from := make([]int32, s.p.items)
	g.pull = make([]float64, len(s.p.shops))
	for _, factor := range []float64{2, 4, 8} {
		for si := range g.pull {
			g.pull[si] = factor * (s.rate[si] + 0.05*float64(s.p.scale.unit))
		}
		copy(from, s.rounded)
		lowest := int64(math.MaxInt64)
		for try := 0; try < tries && !s.stop(); try++ {
			g.set(from)
			if try > 0 {
				for range 1 + r.IntN(4) {
					opts := g.moves[r.IntN(s.p.items)]
					g.swap(opts[r.IntN(len(opts))])
				}
			}
			for before := g.cost + 1; g.cost < before; {
				before = g.cost
				g.moveSingles()
				g.exchange()
			}
			if g.cost <= lowest {
				if g.cost < lowest {
					try = 0
				}
				lowest = g.cost
				copy(from, g.choice)
			}
			s.basket.set(g.choice)
			s.basket.moveSingles()
			s.record(s.basket)
		}
	}
}

// shake looks for a better plan by changing a few items of the best one at random
// and improving the result. A good plan early on keeps the rest of the search
// small. The random numbers are the same for every call to Compute.
func (s *search) shake() {
	r := s.random
	from := s.best
	if from == nil { // nothing below the cutoff yet
		from = slices.Clone(s.rounded)
	}
	for try := 0; try < shakes && !s.stop(); try++ {
		s.basket.set(from)
		for range 2 + r.IntN(4) {
			opts := s.basket.moves[r.IntN(s.p.items)]
			s.basket.swap(opts[r.IntN(len(opts))])
		}
		s.basket.improve(s.scratch, s.stop)
		if s.basket.cost < s.limit {
			s.record(s.basket)
			from, try = s.best, 0
		}
	}
}

// branch splits what n allows: into takes the part that looks best, and n keeps the
// rest. It picks the mode or option the averaged picks are least sure about.
func (s *search) branch(into, n node) {
	p := s.p
	bestShop, bestMode, shopDoubt := -1, int32(0), -1.0
	for si := range p.shops {
		sh := &p.shops[si]
		count, top := 0, int32(-1)
		for m := sh.mode0; m < sh.mode0+sh.modes; m++ {
			if n.mode[m] {
				count++
				if top < 0 || s.modeAvg[m] > s.modeAvg[top] {
					top = m
				}
			}
		}
		if count > 1 && 1-s.modeAvg[top] > shopDoubt {
			bestShop, bestMode, shopDoubt = si, top, 1-s.modeAvg[top]
		}
	}
	bestOption, optionDoubt := int32(-1), -1.0
	for _, opts := range p.byItem {
		count, top := 0, int32(-1)
		for _, o := range opts {
			if n.option[o] {
				count++
				if top < 0 || s.optionAvg[o] > s.optionAvg[top] {
					top = o
				}
			}
		}
		if count > 1 && 1-s.optionAvg[top] > optionDoubt {
			bestOption, optionDoubt = top, 1-s.optionAvg[top]
		}
	}
	// Modes decide more than options, so they go first.
	if bestShop >= 0 {
		sh := &p.shops[bestShop]
		for m := sh.mode0; m < sh.mode0+sh.modes; m++ {
			into.mode[m] = m == bestMode
		}
		n.mode[bestMode] = false
		return
	}
	for _, o := range p.byItem[p.options[bestOption].item] {
		into.option[o] = o == bestOption
	}
	n.option[bestOption] = false
}
