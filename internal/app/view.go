package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// The types below are the JSON of docs/api.md. Pointers are null when missing.

// Best is the offer to buy an item at, not counting shipping.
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
	ID            int64       `json:"id"`
	ShopID        string      `json:"shopId"`
	ShopName      string      `json:"shopName"`
	URL           string      `json:"url"`
	Name          string      `json:"name"`
	ImageURL      *string     `json:"imageUrl"`
	Variant       *string     `json:"variant"`
	PriceDKK      *int64      `json:"priceDkk"`
	Original      *shop.Money `json:"original"`
	VATAdded      bool        `json:"vatAdded"`
	Manual        bool        `json:"manual"`
	PriceAt       *time.Time  `json:"priceAt"`
	Estimate      bool        `json:"estimate"`
	FoundPriceDKK *int64      `json:"foundPriceDkk"`
	Stock         shop.Stock  `json:"stock"`
	Delivery      *string     `json:"delivery"`
	ShippingDKK   *int64      `json:"shippingDkk"`
	State         string      `json:"state"`
	MatchReason   *string     `json:"matchReason"`
	EAN           *string     `json:"ean"`
	MPN           *string     `json:"mpn"`
	CheckedAt     *time.Time  `json:"checkedAt"`
	Error         *string     `json:"error"`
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
	failed   map[int64]bool // pictures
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
	return l, nil
}

func (l *listed) image(id int64) *string { return imageURL(id, l.failed) }

func imageURL(id int64, failed map[int64]bool) *string {
	if id == 0 || failed[id] {
		return nil
	}
	return text(imagePath + strconv.FormatInt(id, 10))
}

func (l *listed) summary(i store.Item) ItemSummary {
	s := ItemSummary{
		ID: i.ID, Name: i.Name, ImageURL: l.image(i.ImageID), Brand: text(i.Brand), Priority: i.Priority, Quantity: i.Quantity,
		Group: i.Group, CreatedAt: i.CreatedAt,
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
		p := l.price(o)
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
	l := &listed{pricer: a.pricer(), offers: map[int64][]store.Offer{}, searches: map[int64][]store.Search{}}
	if l.offers[id], err = tx.OffersOf(id); err != nil {
		return Item{}, err
	}
	if l.searches[id], err = tx.SearchesOf(id); err != nil {
		return Item{}, err
	}
	if l.failed, err = tx.FailedImages(); err != nil {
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
	p := l.price(o)
	out := Offer{
		ID: o.ID, ShopID: o.ShopID, ShopName: o.ShopName, URL: o.URL, Name: o.Name, ImageURL: l.image(o.ImageID),
		Variant: text(o.Variant), PriceDKK: p.dkk, Manual: p.manual, PriceAt: moment(p.at), Estimate: p.estimate,
		FoundPriceDKK: p.found, Stock: o.Stock, Delivery: text(o.Delivery), ShippingDKK: l.shipping(o), State: o.State,
		MatchReason: text(o.MatchReason), EAN: text(o.EAN), MPN: text(o.MPN), CheckedAt: moment(o.CheckedAt), Error: text(o.Error),
	}
	if o.Price != nil && !p.manual {
		out.VATAdded = !o.VATIncluded
		if o.Price.Currency != "DKK" {
			original := *o.Price
			if out.VATAdded {
				original = withVAT(original)
			}
			out.Original = &original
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
		if o.PriceDKK == nil {
			r += 2
		}
		if o.Stock == shop.StockOut {
			r++
		}
		return r
	}
	if d := rank(a) - rank(b); d != 0 || a.PriceDKK == nil {
		return d
	}
	switch {
	case *a.PriceDKK < *b.PriceDKK:
		return -1
	case *a.PriceDKK > *b.PriceDKK:
		return 1
	}
	return 0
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
