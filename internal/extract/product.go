package extract

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// Product is a schema.org Product or ProductGroup as the page describes it. Empty
// fields were not on the page.
type Product struct {
	Name  string
	Brand string
	// URL and Image are absolute.
	URL   string
	Image string
	SKU   string
	MPN   string
	// EAN is digits only and not checked. Package match judges it.
	EAN    string
	Offers []Offer
	// Variants are the members of a ProductGroup.
	Variants []Product

	// id is the "@id", and for a variant after identify what tells it apart.
	id       string
	shipping *shop.Money
}

// Offer is one way to buy a product.
type Offer struct {
	URL  string
	Name string
	SKU  string
	MPN  string
	EAN  string
	// Price is nil if there is none; a price of zero is taken as none.
	Price *shop.Money
	// From means that Price is only the lowest of several, for unknown variants.
	From bool
	// VATIncluded is nil if the page does not say.
	VATIncluded *bool
	Stock       shop.Stock
	// Condition is such as "NewCondition" or "UsedCondition", or "".
	Condition string
	// Shipping is the fee for home delivery in Denmark. Zero means free.
	Shipping *shop.Money
	// Delivery is such as "2-3 days".
	Delivery string
}

// Products returns the products described in JSON-LD, or if there are none, in
// microdata. They can include related products; Product picks the main one.
func (p *Page) Products() []Product {
	if ps := p.products(p.JSONLD()); len(ps) > 0 {
		return ps
	}
	return p.products(p.Microdata())
}

func (p *Page) products(objects []Object) []Product {
	p.left = maxObjects
	var out []Product
	for _, o := range objects {
		if isProduct(o) && len(out) < maxList {
			out = append(out, p.product(o, true))
		}
	}
	return out
}

func isProduct(o Object) bool {
	return o.Is("Product", "ProductGroup", "IndividualProduct", "ProductModel", "SomeProducts")
}

// Product returns the product the page is about. If the page describes several
// products and none of them clearly is the main one, as on a category page, it
// returns false. Several descriptions of the variants of one product are returned as a
// product with Variants.
func (p *Page) Product() (Product, bool) {
	page := p.about()
	first := p.products(p.JSONLD())
	if main, ok := page.main(first, false); ok {
		return main, true
	}
	return page.main(p.products(p.Microdata()), len(first) > 0)
}

// about is what the page says about which product it shows.
type about struct {
	entities map[string]bool // the IDs that a mainEntity refers to
	self     map[string]bool // the page's own addresses, as pageKey
	titles   []string
}

func (p *Page) about() about {
	a := about{
		entities: map[string]bool{},
		self:     map[string]bool{pageKey(p.URL): true, pageKey(p.Canonical()): true},
	}
	for _, o := range p.JSONLD() {
		for _, m := range o.Objects("mainEntity") {
			if id, ok := m["@id"].(string); ok {
				a.entities[id] = true
			}
		}
	}
	add := func(s string) {
		if s != "" && len(a.titles) < 10 {
			a.titles = append(a.titles, s)
		}
	}
	add(p.Meta("og:title"))
	for _, n := range p.Find(func(n *html.Node) bool { return n.DataAtom == atom.Title || n.DataAtom == atom.H1 }) {
		add(Text(n))
	}
	return a
}

// main picks the product the page is about. In doubt means that another source on the
// page describes other products, so a product alone is not enough.
func (a about) main(products []Product, doubt bool) (Product, bool) {
	if len(products) == 1 {
		c := products[0]
		if a.entities[c.id] && c.id != "" || a.isSelf(c) || a.fits(c.Name) {
			return c, true
		}
		return c, !doubt && (len(a.titles) == 0 || len(links(c)) == 0)
	}
	var best []Product
	bestScore := 0
	for _, c := range products {
		score := a.score(c)
		if score > bestScore {
			best, bestScore = nil, score
		}
		if score > 0 && score == bestScore && len(best) < maxTied {
			best = append(best, c)
		}
	}
	return oneProduct(best)
}

// maxTied is far more than the variants of any real product.
const maxTied = 300

func (a about) score(c Product) int {
	score, titled := 0, 0
	if c.id != "" && a.entities[c.id] {
		score += 16
	}
	self := a.isSelf(c)
	if self {
		score += 8
	}
	for _, t := range a.titles {
		s := titleScore(t, c.Name)
		if s == startsWithTitle && !self && len(links(c)) > 0 {
			s = 0 // on a page for a brand or a category, most names start with its title
		}
		titled = max(titled, s)
	}
	score += titled
	if score > 0 && len(c.Offers)+len(c.Variants) > 0 {
		score++
	}
	score *= 1000
	if titled == startOfTitle {
		// "Thing Pro - Shop" is rather about "Thing Pro" than about "Thing".
		score += min(len(c.Name), 999)
	}
	return score
}

// How well a page title fits a product.
const (
	startOfTitle    = 2 // "Thing - Shop" for "Thing"
	startsWithTitle = 3 // "Thing" for "Thing 128 GB black"
	isTitle         = 4
)

func titleScore(title, name string) int {
	title, name = strings.ToLower(title), strings.ToLower(name)
	switch {
	case name == "" || title == "":
		return 0
	case title == name:
		return isTitle
	case startsWith(name, title):
		return startsWithTitle
	case startsWith(title, name):
		return startOfTitle
	}
	return 0
}

// startsWith reports whether s starts with the words in prefix.
func startsWith(s, prefix string) bool {
	rest, ok := strings.CutPrefix(s, prefix)
	return ok && (strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, ","))
}

// fits reports whether a title has at least half of the words in name.
func (a about) fits(name string) bool {
	words := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	want := words(name)
	for _, t := range a.titles {
		have := map[string]bool{}
		for _, w := range words(t) {
			have[w] = true
		}
		n := 0
		for _, w := range want {
			if have[w] {
				n++
			}
		}
		if n > 0 && 2*n >= len(want) {
			return true
		}
	}
	return false
}

func (a about) isSelf(c Product) bool {
	for _, s := range links(c) {
		if u, err := url.Parse(s); err == nil && a.self[pageKey(u)] {
			return true
		}
	}
	return false
}

// links returns the addresses a product gives for itself.
func links(c Product) []string {
	var out []string
	if c.URL != "" {
		out = append(out, c.URL)
	}
	for _, o := range c.Offers {
		if o.URL != "" {
			out = append(out, o.URL)
		}
	}
	return out
}

// oneProduct makes one product of several that fit the page equally well: descriptions
// of the same thing, or of its variants. It returns false if they are neither.
func oneProduct(tied []Product) (Product, bool) {
	var kept, groups []Product
	for _, c := range tied {
		if !slices.ContainsFunc(kept, func(k Product) bool { return strings.EqualFold(k.Name, c.Name) && !otherVariant(k, c) }) {
			kept = append(kept, c)
		}
		if len(c.Variants) > 0 {
			groups = append(groups, c)
		}
	}
	switch {
	case len(kept) == 0:
		return Product{}, false
	case len(kept) == 1:
		return kept[0], true
	case len(groups) == 1:
		return groups[0], true
	case len(groups) > 1:
		return Product{}, false
	}
	name := kept[0].Name
	for i, c := range kept[1:] {
		for _, k := range kept[:i+1] {
			if !otherVariant(k, c) || !strings.EqualFold(k.Name, c.Name) && !samePage(k, c) {
				return Product{}, false
			}
		}
		for !strings.HasPrefix(c.Name, name) {
			_, size := utf8.DecodeLastRuneInString(name)
			name = name[:len(name)-size]
		}
	}
	if name = strings.TrimRight(name, " -–,:/|("); name == "" {
		name = kept[0].Name
	}
	return Product{Name: name, Brand: kept[0].Brand, Image: kept[0].Image, Variants: kept, shipping: kept[0].shipping}, true
}

// otherVariant reports whether a and b are told apart by their barcode, by the
// parameters in their links, or by both SKU and price.
func otherVariant(a, b Product) bool {
	differ := func(x, y string) bool { return x != "" && y != "" && x != y }
	if differ(strings.TrimLeft(a.EAN, "0"), strings.TrimLeft(b.EAN, "0")) {
		return true
	}
	if samePage(a, b) && choice(links(a)[0]) != choice(links(b)[0]) {
		return true
	}
	x, _ := mainOffer(a.Offers)
	y, _ := mainOffer(b.Offers)
	return differ(a.SKU, b.SKU) && x.Price != nil && y.Price != nil && !equal(x.Price, y.Price)
}

// choice returns the part of a link that can choose a variant of the product there.
func choice(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	u = CleanURL(u)
	return u.RawQuery + "#" + u.Fragment
}

// samePage reports whether the links of a and b differ at most in their parameters.
func samePage(a, b Product) bool {
	x, y := links(a), links(b)
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	u, err1 := url.Parse(x[0])
	v, err2 := url.Parse(y[0])
	return err1 == nil && err2 == nil && pageKey(u) == pageKey(v)
}

// pageKey identifies a page whatever its scheme, www, query and last slash.
func pageKey(u *url.URL) string {
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") + strings.TrimRight(u.Path, "/")
}

// product parses o. Variants are only read one level deep.
func (p *Page) product(o Object, withVariants bool) Product {
	id, _ := o["@id"].(string)
	out := Product{
		id:       id,
		Name:     o.Text("name"),
		Brand:    p.nameOf(o, "brand"),
		URL:      p.resolveString(o.Text("url")),
		Image:    p.image(o),
		SKU:      o.Text("sku"),
		MPN:      o.Text("mpn"),
		EAN:      ean(o),
		shipping: p.shipping(o),
	}
	if out.Brand == "" {
		out.Brand = p.nameOf(o, "manufacturer")
	}
	for _, c := range p.Objects(o, "offers") {
		out.Offers = append(out.Offers, p.offers(c)...)
	}
	for i := range out.Offers {
		if out.Offers[i].Condition == "" {
			out.Offers[i].Condition = lastSegment(o.Text("itemCondition"))
		}
	}
	if withVariants {
		for _, c := range p.Objects(o, "hasVariant") {
			v := p.product(c, false)
			if v.Brand == "" {
				v.Brand = out.Brand
			}
			out.Variants = append(out.Variants, v)
		}
	}
	return out
}

// nameOf reads a value that is either a name or an object with a name.
func (p *Page) nameOf(o Object, key string) string {
	if s := o.Text(key); s != "" {
		return s
	}
	for _, c := range p.Objects(o, key) {
		if s := c.Text("name"); s != "" {
			return s
		}
	}
	return ""
}

func (p *Page) image(o Object) string {
	for _, v := range list(o["image"]) {
		s := scalar(v)
		if m, ok := v.(map[string]any); ok && s == "" {
			img := p.follow(m)
			if s = img.Text("contentUrl"); s == "" {
				s = img.Text("url")
			}
		}
		if s = p.resolveString(s); s != "" {
			return s
		}
	}
	return ""
}

// ean returns the first barcode that is all digits, apart from spaces and dashes.
func ean(o Object) string {
	for _, key := range []string{"gtin13", "gtin", "gtin14", "gtin12", "gtin8", "ean", "ean13", "barcode"} {
		for _, v := range list(o[key]) {
			s := strings.NewReplacer(" ", "", "-", "").Replace(scalar(v))
			if s != "" && strings.Trim(s, "0123456789") == "" && strings.Trim(s, "0") != "" {
				return s
			}
		}
	}
	return ""
}

func (p *Page) offers(o Object) []Offer {
	if !o.Is("AggregateOffer") {
		return []Offer{p.offer(o, "")}
	}
	cur := p.currency(o, "")
	var out []Offer
	for _, c := range p.Objects(o, "offers") {
		out = append(out, p.offer(c, cur))
	}
	if len(out) > 0 {
		return out
	}
	one := p.offer(o, "")
	if one.Price == nil {
		low, high := p.money(o["lowPrice"], cur), p.money(o["highPrice"], cur)
		one.Price = positive(low)
		if high != nil {
			one.From = low == nil || *low != *high
		} else if n, err := strconv.Atoi(o.Text("offerCount")); err == nil {
			one.From = n > 1
		}
	}
	return []Offer{one}
}

// offer parses o. The currency is for when o does not state one.
func (p *Page) offer(o Object, currency string) Offer {
	out := Offer{
		URL:       p.resolveString(o.Text("url")),
		Name:      o.Text("name"),
		SKU:       o.Text("sku"),
		MPN:       o.Text("mpn"),
		EAN:       ean(o),
		Stock:     shop.StockUnknown,
		Condition: lastSegment(o.Text("itemCondition")),
		Shipping:  p.shipping(o),
		Delivery:  p.delivery(o),
	}
	for _, v := range list(o["availability"]) {
		if out.Stock = ParseStock(scalar(v)); out.Stock != shop.StockUnknown {
			break
		}
	}
	out.Price, out.VATIncluded = p.price(o, currency)
	return out
}

// price reads the price an ordinary customer pays now, and whether VAT is in it.
func (p *Page) price(o Object, currency string) (*shop.Money, *bool) {
	cur := p.currency(o, currency)
	direct := positive(p.money(o["price"], cur))
	vat := boolean(o["valueAddedTaxIncluded"])

	var chosen *shop.Money
	var chosenVAT *bool
	for _, s := range p.Objects(o, "priceSpecification") {
		if s.Is("DeliveryChargeSpecification", "PaymentChargeSpecification") || !ordinaryPrice(s) {
			continue
		}
		m := positive(p.money(s["price"], p.currency(s, cur)))
		if m == nil {
			continue
		}
		v := boolean(s["valueAddedTaxIncluded"])
		if direct != nil {
			// The specification only explains the price given directly.
			if *m == *direct && v != nil && vat == nil {
				vat = v
			}
			continue
		}
		// With and without VAT are often both listed.
		if chosen == nil || chosenVAT != nil && !*chosenVAT && (v == nil || *v) {
			chosen, chosenVAT = m, v
		}
	}
	if direct != nil {
		return direct, vat
	}
	if chosenVAT == nil {
		chosenVAT = vat
	}
	return chosen, chosenVAT
}

// ordinaryPrice is false for a crossed-out price, a price for members, a price per
// kilo and a price that needs more than one unit.
func ordinaryPrice(s Object) bool {
	switch strings.ToLower(lastSegment(s.Text("priceType"))) {
	case "", "saleprice", "invoiceprice", "regularprice":
	default:
		return false
	}
	if s["validForMemberTier"] != nil || s["referenceQuantity"] != nil {
		return false
	}
	for _, q := range s.Objects("eligibleQuantity") {
		if least := q.Text("minValue"); least != "" && least != "0" && least != "1" {
			return false
		}
	}
	return true
}

var currencyCode = regexp.MustCompile(`^[A-Za-z]{3}$`)

// currency returns the currency o states, or if it states none, otherwise. Without
// that too, a .dk shop means DKK, and for others it is "".
func (p *Page) currency(o Object, otherwise string) string {
	for _, key := range []string{"priceCurrency", "currency"} {
		s := o.Text(key)
		if currencyCode.MatchString(s) {
			return strings.ToUpper(s)
		}
		if c := currencyIn(s); c != "" {
			return c
		}
	}
	if otherwise == "" && strings.HasSuffix(strings.ToLower(p.URL.Hostname()), ".dk") {
		return "DKK"
	}
	return otherwise
}

// ambiguous matches a text that is thousands to people and decimals to machines. Both
// kinds are found where a machine amount belongs.
var ambiguous = regexp.MustCompile(`^[1-9][0-9]{0,2}\.[0-9]{3}$`)

// money reads an amount that should be in machine form, but may be written for
// people. It returns nil if it cannot be read, has no currency, or is a text such as
// "2.843" that can be two amounts: no price is better than one that is 1000 times off.
func (p *Page) money(v any, currency string) *shop.Money {
	for _, v := range list(v) {
		s := scalar(v)
		_, visible := v.(Visible)
		if _, number := v.(json.Number); !number && !visible && ambiguous.MatchString(s) && shop.MinorDigits(currency) < 3 {
			continue
		}
		m, err := ParseDecimal(s, currency)
		if err != nil || visible {
			if currency == "" && currencyIn(s) == "" {
				continue // ParsePrice would assume DKK
			}
			m, err = ParsePrice(s, currency)
		}
		if err == nil && m.Currency != "" {
			return &m
		}
	}
	return nil
}

func positive(m *shop.Money) *shop.Money {
	if m == nil || m.Minor <= 0 {
		return nil
	}
	return m
}

func boolean(v any) *bool {
	b, ok := v.(bool)
	if !ok {
		switch strings.ToLower(lastSegment(scalar(v))) {
		case "true":
			b = true
		case "false":
		default:
			return nil
		}
	}
	return &b
}

var (
	pickup       = regexp.MustCompile(`(?i)afhent|pick.?up|click|collect|butik|store|pakkeshop|pakkeboks|parcel ?shop|locker|service ?point|udleveringssted`)
	homeDelivery = regexp.MustCompile(`(?i)hjem|privat|til døren|home|door`)
)

// shipping returns the fee for home delivery in Denmark from shippingDetails.
//
// Rates for other countries and for collecting the parcel are left out. A rate that
// names Denmark beats one that names no country, and one called home delivery beats
// one with no label. Of what is left the cheapest counts, except that a free rate
// beside paid ones without a label is passed over: it is usually collection in the
// store, and showing shipping too high is better than hiding it.
func (p *Page) shipping(o Object) *shop.Money {
	type rate struct {
		money *shop.Money
		rank  int
	}
	var rates []rate
	best := 0
	for _, d := range p.Objects(o, "shippingDetails") {
		country, ok := p.shipsToDenmark(d)
		if !ok {
			continue
		}
		label := strings.Join([]string{d.Text("name"), d.Text("shippingLabel"), d.Text("description"), lastSegment(d.Text("shippingMethod")), lastSegment(d.Text("fulfillmentType"))}, " ")
		home := homeDelivery.MatchString(label)
		if pickup.MatchString(label) && !home {
			continue
		}
		rank := 1
		if home {
			rank++
		}
		if country {
			rank += 2
		}
		for _, r := range p.Objects(d, "shippingRate") {
			v := r["value"]
			if v == nil {
				v = r["maxValue"]
			}
			if m := p.money(v, p.currency(r, "")); m != nil {
				rates = append(rates, rate{m, rank})
				best = max(best, rank)
			}
		}
	}
	var out *shop.Money
	for _, r := range rates {
		if r.rank != best {
			continue
		}
		unlabelled := best%2 == 1
		switch {
		case out == nil,
			unlabelled && out.Minor == 0,
			r.money.Minor < out.Minor && !(unlabelled && r.money.Minor == 0):
			out = r.money
		}
	}
	return out
}

// shipsToDenmark reports whether details d apply to Denmark, and whether they say so
// themselves.
func (p *Page) shipsToDenmark(d Object) (named, ok bool) {
	if no := boolean(d["doesNotShip"]); no != nil && *no {
		return false, false
	}
	countries := 0
	for _, dest := range p.Objects(d, "shippingDestination") {
		codes := list(dest["addressCountry"])
		for _, c := range codes {
			s := scalar(c)
			if m, isObject := c.(map[string]any); isObject {
				s = Object(m).Text("name")
			}
			countries++
			switch strings.ToUpper(s) {
			case "DK", "DNK", "DENMARK", "DANMARK":
				return true, true
			}
		}
	}
	return false, countries == 0
}

// delivery adds up handling and transit time, such as "2-3 days".
func (p *Page) delivery(o Object) string {
	for _, d := range p.Objects(o, "shippingDetails") {
		if _, ok := p.shipsToDenmark(d); !ok {
			continue
		}
		for _, t := range p.Objects(d, "deliveryTime") {
			least, most, found := 0, 0, false
			for _, key := range []string{"handlingTime", "transitTime"} {
				for _, q := range p.Objects(t, key) {
					unit := strings.ToUpper(q.Text("unitCode"))
					lo, err1 := strconv.Atoi(q.Text("minValue"))
					hi, err2 := strconv.Atoi(q.Text("maxValue"))
					if err2 != nil || hi < 0 || hi > 365 || unit != "" && unit != "DAY" && unit != "D" {
						continue
					}
					if err1 != nil || lo < 0 || lo > hi {
						lo = 0
					}
					least, most, found = least+lo, most+hi, true
				}
			}
			switch {
			case !found || most == 0:
			case most == 1 && least == 1:
				return "1 day"
			case least == most:
				return fmt.Sprintf("%d days", most)
			default:
				return fmt.Sprintf("%d-%d days", least, most)
			}
		}
	}
	return ""
}

// OpenGraph returns what the page's meta tags say. The price needs the product tags
// that shops add for Facebook.
func (p *Page) OpenGraph() Product {
	out := Product{
		Name:  p.Meta("og:title", "twitter:title"),
		Brand: p.Meta("product:brand", "og:brand"),
		URL:   p.resolveString(p.Meta("og:url")),
		Image: p.resolveString(p.Meta("og:image:secure_url", "og:image", "twitter:image")),
		SKU:   p.Meta("product:retailer_item_id"),
		MPN:   p.Meta("product:mfr_part_no"),
	}
	out.EAN = ean(Object{"gtin": p.Meta("product:ean", "product:gtin", "product:upc")})
	cur := p.currency(Object{"priceCurrency": p.Meta("product:sale_price:currency", "product:price:currency", "og:price:currency")}, "")
	price := positive(p.money(p.Meta("product:sale_price:amount", "product:price:amount", "og:price:amount"), cur))
	out.shipping = positive(p.money(p.Meta("product:shipping_cost:amount"), p.currency(Object{"priceCurrency": p.Meta("product:shipping_cost:currency")}, "")))
	if price != nil {
		out.Offers = []Offer{{Price: price, Stock: ParseStock(p.Meta("product:availability", "og:availability")), Condition: p.Meta("product:condition")}}
	}
	return out
}

// ShopProduct turns the page's main product into a shop.Product, with an absolute
// URL without tracking parameters. Prices count as including VAT unless the page
// says otherwise. ShopID and FetchedAt are left empty.
//
// If the product has variants, the one the page's own address points at is chosen.
// If the address does not say, Variants is filled, Price is nil and there is no
// error. Every variant then has a URL that chooses it when it is read again: the
// shop's own link, or if there is none, the page's with "#variant=<ID>" added. The
// barcode and part number of the product as a whole are left out, since they are those
// of one variant or of all.
//
// A product that is used, refurbished or damaged has that in front of its name, or of
// the variant's, unless the name says so already: "Used: Thing".
//
// If there is a product but no price, or only a name, the error is shop.ErrPartial; if
// there is not even a name, it is shop.ErrNotProduct.
func (p *Page) ShopProduct() (shop.Product, error) {
	src, found := p.Product()
	og := p.OpenGraph()
	if !found {
		if src = og; len(p.Products()) > 1 {
			// The page lists several products, so its price could be for any of them.
			og.Offers, src.Offers = nil, nil
		}
	}
	if src.Name == "" {
		if src.Name = og.Name; src.Name == "" {
			return shop.Product{}, shop.ErrNotProduct
		}
	}
	out := shop.Product{
		URL: p.address().String(), Name: src.Name, Brand: src.Brand, Image: src.Image,
		EAN: src.EAN, MPN: src.MPN, VATIncluded: true, Stock: shop.StockUnknown,
	}

	src.Offers = newOnly(src.Offers)
	offers := src.Offers
	if len(offers) == 0 {
		offers = og.Offers
	}
	if variants := p.identify(variantsOf(src)); len(variants) > 0 {
		if len(variants) > 1 {
			out.EAN, out.MPN = "", ""
		}
		v, ok := p.chosen(variants)
		if !ok {
			// The address can name a variant that is gone.
			out.URL = withoutFragment(p.Canonical().String())
			named := distinct(variants, func(v Product) string { return variantName(src.Name, v.Name) })
			for _, v := range variants {
				name := variantName(src.Name, v.Name)
				if !named {
					name = strings.TrimSpace(name + " (" + v.id + ")")
				}
				o, _ := mainOffer(v.Offers)
				name = withCondition(name, src.Name, o)
				if o.From {
					o.Price = nil
				}
				sv := shop.Variant{ID: v.id, Name: name, URL: v.URL, Image: v.Image, Price: o.Price, Stock: o.Stock, EAN: v.EAN, MPN: v.MPN}
				if o.VATIncluded != nil {
					out.VATIncluded = *o.VATIncluded
				}
				if sv.Stock == "" {
					sv.Stock = shop.StockUnknown
				}
				out.Variants = append(out.Variants, sv)
			}
			if out.Image == "" {
				out.Image = firstNonEmpty(out.Variants[0].Image, og.Image)
			}
			return out, nil
		}
		offers = v.Offers
		out.Variant = variantName(src.Name, v.Name)
		out.URL = firstNonEmpty(v.URL, out.URL)
		out.Image = firstNonEmpty(v.Image, out.Image)
		out.EAN = firstNonEmpty(v.EAN, out.EAN)
		out.MPN = firstNonEmpty(v.MPN, out.MPN)
		if v.shipping != nil {
			src.shipping = v.shipping
		}
	}
	out.Image = firstNonEmpty(out.Image, og.Image)

	o, ok := mainOffer(offers)
	if ok {
		out.Stock, out.Delivery, out.Shipping = o.Stock, o.Delivery, o.Shipping
		out.EAN = firstNonEmpty(out.EAN, o.EAN)
		out.MPN = firstNonEmpty(out.MPN, o.MPN)
		if o.VATIncluded != nil {
			out.VATIncluded = *o.VATIncluded
		}
		if !o.From {
			out.Price = o.Price
		}
		if out.Variant != "" {
			out.Variant = withCondition(out.Variant, out.Name, o)
		} else {
			out.Name = withCondition(out.Name, "", o)
		}
	}
	if out.Shipping == nil {
		out.Shipping = src.shipping
	}
	if out.Shipping == nil {
		out.Shipping = og.shipping
	}
	if out.Price == nil {
		return out, shop.ErrPartial
	}
	return out, nil
}

// variantsOf returns the variants of a group, or of a product that lists each
// variant as an offer. One variant is no choice, but it is returned if it is all a
// group has.
func variantsOf(src Product) []Product {
	if len(src.Variants) > 0 {
		out := make([]Product, len(src.Variants))
		for i, v := range src.Variants {
			if v.URL == "" && len(v.Offers) > 0 {
				v.URL = v.Offers[0].URL
			}
			v.URL = cleanString(v.URL)
			out[i] = v
		}
		return out
	}
	var out []Product
	samePrice := true
	for _, o := range src.Offers {
		v := Product{Name: firstNonEmpty(o.Name, o.SKU), URL: cleanString(o.URL), SKU: o.SKU, MPN: o.MPN, EAN: o.EAN, Offers: []Offer{o}}
		if slices.ContainsFunc(out, func(b Product) bool { return b.SKU == v.SKU && b.URL == v.URL && b.EAN == v.EAN && b.Name == v.Name }) {
			continue
		}
		samePrice = samePrice && (len(out) == 0 || equal(o.Price, out[0].Offers[0].Price))
		if out = append(out, v); len(out) == maxTied {
			break
		}
	}
	if len(out) < 2 {
		return nil
	}
	for _, f := range []func(Product) string{
		func(v Product) string { return firstNonEmpty(v.SKU, v.URL) },
		func(v Product) string { return v.URL },
		func(v Product) string { return v.EAN },
	} {
		if distinct(out, f) {
			return out
		}
	}
	// Names alone can also be of ways to buy the same thing, which cost the same.
	if !samePrice && distinct(out, func(v Product) string { return v.Name }) {
		return out
	}
	return nil // several offers for the same thing
}

func equal(a, b *shop.Money) bool { return a == b || a != nil && b != nil && *a == *b }

// newOnly leaves out what is not new, if there is anything new.
func newOnly(offers []Offer) []Offer {
	var out []Offer
	for _, o := range offers {
		if o.condition() == "" {
			out = append(out, o)
		}
	}
	if len(out) == 0 {
		return offers
	}
	return out
}

// condition returns "Used", "Refurbished" or "Damaged", or "" for new products.
func (o Offer) condition() string {
	switch strings.TrimSuffix(strings.ToLower(o.Condition), "condition") {
	case "used":
		return "Used"
	case "refurbished":
		return "Refurbished"
	case "damaged":
		return "Damaged"
	}
	return ""
}

// withCondition puts the condition of o in front of name, if it is not new and neither
// name nor beside says so. It is in front so that shortening a name keeps it.
func withCondition(name, beside string, o Offer) string {
	c := o.condition()
	if c == "" || name == "" || match.Used(name) || match.Used(beside) {
		return name
	}
	return c + ": " + name
}

// address returns the page's address to read it again. That is the canonical one,
// unless parameters are missing in it, since they can choose a variant.
func (p *Page) address() *url.URL {
	own, canonical := CleanURL(p.URL), p.Canonical()
	have := canonical.Query()
	for key, values := range own.Query() {
		if !slices.Equal(have[key], values) {
			own.Fragment, own.RawFragment = "", ""
			return own
		}
	}
	return canonical
}

// variantKey starts the fragment that chooses a variant without a link of its own.
const variantKey = "variant="

// identify gives each variant an id that is its own, and a link if it has none or
// shares it with the others. The id is the SKU, or if that is missing or the same for
// several, the first other detail that tells them apart.
func (p *Page) identify(variants []Product) []Product {
	if len(variants) < 2 {
		return variants
	}
	ownCodes(variants)
	id := func(v Product) string { return v.Name }
	for _, f := range []func(Product) string{
		func(v Product) string { return v.SKU },
		func(v Product) string { return v.EAN },
		func(v Product) string { return v.MPN },
		func(v Product) string { return v.URL },
	} {
		if distinct(variants, f) {
			id = f
			break
		}
	}
	ids := map[string]bool{}
	for i := range variants {
		variants[i].id = id(variants[i])
		ids[variants[i].id] = true
	}
	if distinct(variants, func(v Product) string { return v.URL }) {
		return variants
	}
	page := p.Canonical()
	// The address may already choose a variant, in the shop's own way.
	page.RawQuery = keepParams(page.RawQuery, func(_, value string) bool { return !ids[value] })
	for i := range variants {
		page.Fragment, page.RawFragment = variantKey+variants[i].id, ""
		variants[i].URL = page.String()
	}
	return variants
}

// ownCodes keeps only the barcodes and part numbers that are of a single variant. Some
// shops give all of them the one of the product.
func ownCodes(variants []Product) {
	count := map[string]int{}
	for i := range variants {
		v := &variants[i]
		for n := range v.Offers {
			o := &v.Offers[n]
			v.EAN, v.MPN = firstNonEmpty(v.EAN, o.EAN), firstNonEmpty(v.MPN, o.MPN)
			o.EAN, o.MPN = "", ""
		}
		count["ean "+v.EAN]++
		count["mpn "+strings.ToUpper(v.MPN)]++
	}
	for i := range variants {
		v := &variants[i]
		if count["ean "+v.EAN] > 1 {
			v.EAN = ""
		}
		if count["mpn "+strings.ToUpper(v.MPN)] > 1 {
			v.MPN = ""
		}
	}
}

// distinct reports whether every variant has a value of its own.
func distinct(variants []Product, value func(Product) string) bool {
	seen := map[string]bool{"": true}
	for _, v := range variants {
		s := value(v)
		if seen[s] {
			return false
		}
		seen[s] = true
	}
	return true
}

// chosen returns the variant the page's address points at: the only one, the one
// whose link has the same path and whose parameters are all in the address, or the
// one whose id is in the fragment or a parameter, as in "?variant=SEVEN-9077".
func (p *Page) chosen(variants []Product) (Product, bool) {
	if len(variants) == 1 {
		return variants[0], true
	}
	have := p.URL.Query()
	linked := func(v Product) bool {
		u, err := url.Parse(v.URL)
		if err != nil || v.URL == "" || strings.HasPrefix(u.Fragment, variantKey) || pageKey(u) != pageKey(p.URL) {
			return false
		}
		for key, want := range u.Query() {
			if have.Get(key) != want[0] {
				return false
			}
		}
		return true
	}
	return only(variants, func(v Product) bool {
		id, ok := strings.CutPrefix(p.URL.Fragment, variantKey)
		return ok && id == v.id
	}, func(v Product) bool {
		// A link with parameters says more than one without.
		return strings.Contains(v.URL, "?") && linked(v)
	}, linked, func(v Product) bool {
		for _, values := range have {
			for _, s := range values {
				if s == v.id && s != "" {
					return true
				}
			}
		}
		return false
	})
}

// only returns the variant that is alone in passing a test. The first test that one
// passes decides.
func only(variants []Product, tests ...func(Product) bool) (Product, bool) {
	for _, test := range tests {
		match, n := Product{}, 0
		for _, v := range variants {
			if test(v) {
				match = v
				n++
			}
		}
		if n == 1 {
			return match, true
		}
	}
	return Product{}, false
}

// variantName leaves out the product's name in front of what sets the variant apart,
// and Shopify's name for a product without choices.
func variantName(product, variant string) string {
	if variant == "Default Title" {
		return ""
	}
	if len(variant) >= len(product) && strings.EqualFold(variant[:len(product)], product) {
		rest := variant[len(product):]
		if short := strings.TrimLeft(rest, " -–,:/|"); short != rest || rest == "" {
			return short
		}
	}
	return variant
}

func withoutFragment(s string) string {
	s, _, _ = strings.Cut(s, "#")
	return s
}

// mainOffer picks the offer to buy: new before used, in stock before not, and then
// the cheapest.
func mainOffer(offers []Offer) (Offer, bool) {
	rank := func(o Offer) (r int) {
		if o.Price != nil {
			r += 8
		}
		if o.condition() == "" {
			r += 16
		}
		switch o.Stock {
		case shop.StockIn:
			r += 2
		case shop.StockUnknown:
			r++
		}
		return r
	}
	best := -1
	for i, o := range offers {
		if best < 0 || rank(o) > rank(offers[best]) ||
			rank(o) == rank(offers[best]) && o.Price != nil && o.Price.Currency == offers[best].Price.Currency && o.Price.Minor < offers[best].Price.Minor {
			best = i
		}
	}
	if best < 0 {
		return Offer{}, false
	}
	return offers[best], true
}

func cleanString(s string) string {
	u, err := url.Parse(s)
	if err != nil || s == "" {
		return ""
	}
	return CleanURL(u).String()
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
