package app

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// The types below are the JSON of docs/api.md. Pointers are null when missing.

// Best is the offer to buy an item at, not counting shipping. The price is for one unit
// when as many are bought as Marc wants.
type Best struct {
	OfferID  int64      `json:"offerId"`
	ShopID   string     `json:"shopId"`
	ShopName string     `json:"shopName"`
	PriceDKK int64      `json:"priceDkk"`
	Stock    shop.Stock `json:"stock"`
	Estimate bool       `json:"estimate"`
	Manual   bool       `json:"manual"`
}

// ItemSummary is an item in the list.
type ItemSummary struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Variant         *string    `json:"variant"`
	ImageURL        *string    `json:"imageUrl"`
	Brand           *string    `json:"brand"`
	Priority        string     `json:"priority"`
	Quantity        int64      `json:"quantity"`
	Group           shop.Group `json:"group"`
	Best            *Best      `json:"best"`
	OfferCount      int        `json:"offerCount"`
	SuggestionCount int        `json:"suggestionCount"`
	Status          string     `json:"status"`
	OutOfStock      bool       `json:"outOfStock"`
	CreatedAt       time.Time  `json:"createdAt"`

	Project *ProjectRef `json:"project"`
	Buyer   string      `json:"buyer"`
}

// Item is an item with everything about it.
type Item struct {
	ItemSummary
	EAN           *string        `json:"ean"`
	MPN           *string        `json:"mpn"`
	Notes         string         `json:"notes"`
	Offers        []Offer        `json:"offers"`
	Variants      []Variant      `json:"variants"`
	History       []History      `json:"history"`
	SearchedShops []SearchedShop `json:"searchedShops"`
}

// Offer is an item at one shop.
type Offer struct {
	ID             int64           `json:"id"`
	ShopID         string          `json:"shopId"`
	ShopName       string          `json:"shopName"`
	URL            string          `json:"url"`
	Name           string          `json:"name"`
	ImageURL       *string         `json:"imageUrl"`
	Variant        *string         `json:"variant"`
	PriceDKK       *int64          `json:"priceDkk"`
	Original       *shop.Money     `json:"original"`
	VAT            string          `json:"vat"`
	VATAdded       bool            `json:"vatAdded"`
	QuantityPrices []QuantityPrice `json:"quantityPrices"`
	Manual         bool            `json:"manual"`
	PriceAt        *time.Time      `json:"priceAt"`
	Estimate       bool            `json:"estimate"`
	FoundPriceDKK  *int64          `json:"foundPriceDkk"`
	Stock          shop.Stock      `json:"stock"`
	Delivery       *string         `json:"delivery"`
	ShippingDKK    *int64          `json:"shippingDkk"`
	State          string          `json:"state"`
	MatchReason    *string         `json:"matchReason"`
	EAN            *string         `json:"ean"`
	MPN            *string         `json:"mpn"`
	CheckedAt      *time.Time      `json:"checkedAt"`
	Error          *string         `json:"error"`

	best *int64 // the unit price at the item's quantity, to sort by
}

// What was done to the listed price of an Offer.
const (
	vatIncluded  = "included"
	vatAdded     = "added"
	vatConverted = "converted" // another country's VAT was replaced by Danish VAT
)

// QuantityPrice is the unit price from a certain quantity.
type QuantityPrice struct {
	From     int   `json:"from"`
	PriceDKK int64 `json:"priceDkk"`
}

// Variant is one choice, such as a colour.
type Variant struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	ImageURL *string    `json:"imageUrl"`
	PriceDKK *int64     `json:"priceDkk"`
	Stock    shop.Stock `json:"stock"`
}

// History is how the lowest price at one shop has changed.
type History struct {
	ShopID   string         `json:"shopId"`
	ShopName string         `json:"shopName"`
	Points   []HistoryPoint `json:"points"`
}

// HistoryPoint is a price from a moment on.
type HistoryPoint struct {
	At       time.Time `json:"at"`
	PriceDKK int64     `json:"priceDkk"`
}

// SearchedShop is the outcome of looking for an item at a shop.
type SearchedShop struct {
	ShopID   string  `json:"shopId"`
	ShopName string  `json:"shopName"`
	Result   string  `json:"result"`
	Message  *string `json:"message"`
}

// Item statuses.
const (
	statusReady        = "ready"
	statusSearching    = "searching"
	statusNeedsVariant = "needs_variant"
	statusNeedsPrice   = "needs_price"
)

func text(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func moment(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// listed is what is needed to show items.
type listed struct {
	pricer
	items    []store.Item
	offers   map[int64][]store.Offer
	searches map[int64][]store.Search
	failed   map[int64]bool  // pictures
	units    map[int64]int64 // how many units count for the quantity discount, by offer
	projects map[int64]*ProjectRef
}

func (a *App) load(tx *store.Tx) (*listed, error) {
	l := &listed{pricer: a.pricer(), offers: map[int64][]store.Offer{}, searches: map[int64][]store.Search{}}
	var err error
	if l.items, err = tx.ActiveItems(); err != nil {
		return nil, err
	}
	if l.failed, err = tx.FailedImages(); err != nil {
		return nil, err
	}
	if l.projects, err = projectRefs(tx); err != nil {
		return nil, err
	}
	offers, err := tx.ActiveOffers()
	if err != nil {
		return nil, err
	}
	for _, o := range offers {
		l.offers[o.ItemID] = append(l.offers[o.ItemID], o)
	}
	searches, err := tx.ActiveSearches()
	if err != nil {
		return nil, err
	}
	for _, s := range searches {
		l.searches[s.ItemID] = append(l.searches[s.ItemID], s)
	}
	l.units = l.together()
	return l, nil
}

// of returns the part of l that one buyer pays for, which is planned on its own.
func (l *listed) of(buyer string) *listed {
	part := *l
	part.items = nil
	for _, i := range l.items {
		if i.Buyer == buyer {
			part.items = append(part.items, i)
		}
	}
	return &part
}

// twins returns the items of one buyer that are the same product, added more than once,
// and are to be bought now. They are ordered together. Every such item is in one group,
// mostly alone. offers holds the offers that the plan may use, in the same order for each
// item in a group.
func (l *listed) twins() (groups [][]store.Item, offers map[int64][]store.Offer) {
	offers = map[int64][]store.Offer{}
	known := map[string]int{}
	for _, i := range l.items {
		if i.Priority != Now || i.NeedsChoice {
			continue
		}
		looks := map[int64]string{} // what the plan knows about each offer
		linked := false
		for _, o := range l.offers[i.ID] {
			if o.State != store.Accepted {
				continue
			}
			p := l.price(o, 1)
			b, _ := json.Marshal([]any{o.ShopID, o.URL, o.VariantID, o.Variant, p.dkk, p.manual, p.estimate, o.QuantityPrices, o.Stock, l.shipping(o)})
			looks[o.ID] = string(b)
			linked = linked || o.URL != ""
			offers[i.ID] = append(offers[i.ID], o)
		}
		slices.SortStableFunc(offers[i.ID], func(a, b store.Offer) int { return strings.Compare(looks[a.ID], looks[b.ID]) })
		key := i.Buyer + "\n" + string(i.Group)
		for _, o := range offers[i.ID] {
			key += "\n" + looks[o.ID]
		}
		// Without a link, two different products can look the same.
		if n, ok := known[key]; ok && linked {
			groups[n] = append(groups[n], i)
			continue
		}
		known[key] = len(groups)
		groups = append(groups, []store.Item{i})
	}
	return groups, offers
}

// quantityOf returns how many units items are together.
func quantityOf(items []store.Item) (sum int64) {
	for _, i := range items {
		sum += i.Quantity
	}
	return sum
}

// together returns how many units count for the quantity discount of each offer. That is
// the quantity of the item and its twins. Bambu Lab counts all variants of a product in
// one order. Everything of one buyer in that group that is to be bought now is one order,
// so those are added up.
func (l *listed) together() map[int64]int64 {
	units := map[int64]int64{}
	page := func(o store.Offer) string {
		link, _, _ := strings.Cut(o.URL, "?")
		return link
	}
	now := map[int64]string{} // the buyer and page of each offer that will be bought
	sums := map[string]int64{}
	for _, i := range l.items {
		var usable []store.Offer
		for _, o := range l.offers[i.ID] {
			units[o.ID] = i.Quantity
			if l.usable(o) {
				usable = append(usable, o)
			}
		}
		// With several offers to choose from, it is not known yet which it will be.
		if i.Group == shop.GroupBambuLab && i.Priority == Now && !i.NeedsChoice && len(usable) == 1 && usable[0].URL != "" {
			order := i.Buyer + " " + page(usable[0])
			now[usable[0].ID] = order
			sums[order] += i.Quantity
		}
	}
	groups, offers := l.twins()
	for _, items := range groups {
		for _, i := range items {
			for _, o := range offers[i.ID] {
				units[o.ID] = quantityOf(items)
			}
		}
	}
	for offer, order := range now {
		units[offer] = sums[order]
	}
	return units
}

// usable reports whether the plan can use o.
func (l *listed) usable(o store.Offer) bool {
	return o.State == store.Accepted && o.Stock != shop.StockOut && l.price(o, 1).dkk != nil
}

// unitPrice is the price of o for one unit in the order it would be bought in.
func (l *listed) unitPrice(o store.Offer) price { return l.price(o, l.units[o.ID]) }

func (l *listed) image(id int64) *string { return imageURL(id, l.failed) }

func imageURL(id int64, failed map[int64]bool) *string {
	if id == 0 || failed[id] {
		return nil
	}
	return text(imagePath + strconv.FormatInt(id, 10))
}

func (l *listed) summary(i store.Item) ItemSummary {
	s := ItemSummary{
		ID: i.ID, Name: i.Name, Variant: text(i.Variant), ImageURL: l.image(i.ImageID), Brand: text(i.Brand), Priority: i.Priority,
		Quantity: i.Quantity, Group: i.Group, CreatedAt: i.CreatedAt, Project: l.projects[i.ProjectID], Buyer: i.Buyer,
	}
	inStock := false
	for _, o := range l.offers[i.ID] {
		switch o.State {
		case store.Suggested:
			s.SuggestionCount++
			continue
		case store.Rejected:
			continue
		}
		s.OfferCount++
		inStock = inStock || o.Stock != shop.StockOut
		p := l.unitPrice(o)
		if p.dkk == nil {
			continue
		}
		b := Best{o.ID, o.ShopID, o.ShopName, *p.dkk, o.Stock, p.estimate, p.manual}
		if s.Best == nil || better(b, *s.Best) {
			s.Best = &b
		}
	}
	s.OutOfStock = s.OfferCount > 0 && !inStock && !i.NeedsChoice
	switch {
	case slices.ContainsFunc(l.searches[i.ID], func(q store.Search) bool { return q.State == store.Searching }):
		s.Status = statusSearching
	case i.NeedsChoice:
		s.Status = statusNeedsVariant
	case s.Best == nil:
		s.Status = statusNeedsPrice
	default:
		s.Status = statusReady
	}
	return s
}

// better reports whether a beats b: an offer that can be bought first, then the lowest
// price.
func better(a, b Best) bool {
	if out := a.Stock == shop.StockOut; out != (b.Stock == shop.StockOut) {
		return !out
	}
	return a.PriceDKK < b.PriceDKK
}

// item shows one item on the list.
func (a *App) item(tx *store.Tx, id int64) (Item, error) {
	i, err := tx.ActiveItem(id)
	if err != nil {
		return Item{}, err
	}
	l, err := a.load(tx)
	if err != nil {
		return Item{}, err
	}
	variants, err := tx.Variants(id)
	if err != nil {
		return Item{}, err
	}
	points, err := tx.PricePoints(id)
	if err != nil {
		return Item{}, err
	}

	out := Item{
		ItemSummary: l.summary(i), EAN: text(i.EAN), MPN: text(i.MPN), Notes: i.Notes,
		Offers: []Offer{}, Variants: []Variant{}, SearchedShops: []SearchedShop{},
		History: history(l.offers[id], points),
	}
	for _, o := range l.offers[id] {
		out.Offers = append(out.Offers, l.offer(o))
	}
	slices.SortStableFunc(out.Offers, compareOffers)
	for _, v := range variants {
		w := Variant{ID: v.ID, Name: v.Name, ImageURL: l.image(v.ImageID), Stock: v.Stock}
		if v.Price != nil {
			if dkk, ok := l.dkk(*v.Price, v.VATIncluded); ok {
				w.PriceDKK = &dkk
			}
		}
		out.Variants = append(out.Variants, w)
	}
	for _, s := range l.searches[id] {
		out.SearchedShops = append(out.SearchedShops, SearchedShop{s.ShopID, s.ShopName, s.State, text(s.Error)})
	}
	return out, nil
}

func (l *listed) offer(o store.Offer) Offer {
	p := l.price(o, 1)
	out := Offer{
		ID: o.ID, ShopID: o.ShopID, ShopName: o.ShopName, URL: o.URL, Name: o.Name, ImageURL: l.image(o.ImageID),
		Variant: text(o.Variant), PriceDKK: p.dkk, Manual: p.manual, PriceAt: moment(p.at), Estimate: p.estimate,
		FoundPriceDKK: p.found, Stock: o.Stock, Delivery: text(o.Delivery), ShippingDKK: l.shipping(o), State: o.State,
		MatchReason: text(o.MatchReason), EAN: text(o.EAN), MPN: text(o.MPN), CheckedAt: moment(o.CheckedAt), Error: text(o.Error),
		VAT: vatIncluded, QuantityPrices: []QuantityPrice{}, best: l.unitPrice(o).dkk,
	}
	if o.Price != nil && !p.manual {
		switch {
		case !o.VATIncluded:
			out.VAT, out.VATAdded = vatAdded, true
		case o.VATConverted:
			out.VAT = vatConverted
		}
		original := o.Price
		if o.Listed != nil {
			original = o.Listed
		}
		if out.VAT != vatIncluded || original.Currency != "DKK" {
			out.Original = original
		}
		for _, q := range o.QuantityPrices {
			if v, ok := l.dkk(q.Price, o.VATIncluded); ok {
				out.QuantityPrices = append(out.QuantityPrices, QuantityPrice{q.From, v})
			}
		}
		if p.dkk == nil && out.Error == nil {
			out.Error = text("There is no exchange rate for " + o.Price.Currency + " yet.")
		}
	}
	return out
}

// compareOffers orders accepted before suggested before rejected, and within those the
// best first.
func compareOffers(a, b Offer) int {
	rank := func(o Offer) int {
		r := 4 * slices.Index([]string{store.Accepted, store.Suggested, store.Rejected}, o.State)
		if o.best == nil {
			r += 2
		}
		if o.Stock == shop.StockOut {
			r++
		}
		return r
	}
	if d := rank(a) - rank(b); d != 0 || a.best == nil {
		return d
	}
	return cmp.Compare(*a.best, *b.best)
}

// history follows the lowest price at each shop over time, counting the offers that are
// accepted now.
func history(offers []store.Offer, points []store.PricePoint) []History {
	accepted := map[int64]bool{}
	names := map[string]string{}
	for _, o := range offers {
		if o.State == store.Accepted {
			accepted[o.ID] = true
			names[o.ShopID] = o.ShopName
		}
	}
	current := map[string]map[int64]int64{} // the price of each offer, by shop
	byShop := map[string]*History{}
	out := []History{}
	for _, p := range points {
		if !accepted[p.OfferID] {
			continue
		}
		h := byShop[p.ShopID]
		if h == nil {
			h = &History{ShopID: p.ShopID, ShopName: names[p.ShopID]}
			byShop[p.ShopID], current[p.ShopID] = h, map[int64]int64{}
		}
		current[p.ShopID][p.OfferID] = p.DKK
		lowest := p.DKK
		for _, v := range current[p.ShopID] {
			lowest = min(lowest, v)
		}
		if n := len(h.Points); n == 0 || h.Points[n-1].PriceDKK != lowest {
			h.Points = append(h.Points, HistoryPoint{p.At, lowest})
		}
	}
	for _, h := range byShop {
		out = append(out, *h)
	}
	slices.SortFunc(out, func(a, b History) int { return strings.Compare(a.ShopName+"\x00"+a.ShopID, b.ShopName+"\x00"+b.ShopID) })
	return out
}
