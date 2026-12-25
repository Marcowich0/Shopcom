package extract

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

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
	var out []Product
	for _, o := range objects {
		if isProduct(o) {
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
// returns false.
func (p *Page) Product() (Product, bool) {
	products := p.Products()
	if len(products) == 1 {
		return products[0], true
	}
	main := map[string]bool{}
	for _, o := range p.JSONLD() {
		for _, m := range o.Objects("mainEntity") {
			if id, ok := m["@id"].(string); ok {
				main[id] = true
			}
		}
	}
	self := map[string]bool{pageKey(p.URL): true, pageKey(p.Canonical()): true}
	titles := []string{p.Meta("og:title")}
	for _, n := range p.Find(func(n *html.Node) bool { return n.DataAtom == atom.Title || n.DataAtom == atom.H1 }) {
		titles = append(titles, Text(n))
	}

	best, bestScore := -1, 0
	for i, c := range products {
		score := 0
		if c.id != "" && main[c.id] {
			score += 16
		}
		if p.isSelf(c, self) {
			score += 8
		}
		titled := 0
		for _, t := range titles {
			titled = max(titled, titleScore(t, c.Name))
		}
		score += titled
		if score > 0 && len(c.Offers)+len(c.Variants) > 0 {
			score++
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return Product{}, false
	}
	return products[best], true
}

// titleScore says how well a page title fits a product: 4 if it is the name, 2 if it
// starts with it, as in "Thing - Shop".
func titleScore(title, name string) int {
	rest, ok := strings.CutPrefix(strings.ToLower(title), strings.ToLower(name))
	switch {
	case name == "" || !ok:
		return 0
	case rest == "":
		return 4
	case strings.HasPrefix(rest, " "), strings.HasPrefix(rest, ","):
		return 2
	}
	return 0
}

func (p *Page) isSelf(c Product, self map[string]bool) bool {
	urls := []string{c.URL}
	for _, o := range c.Offers {
		urls = append(urls, o.URL)
	}
	for _, s := range urls {
		if u, err := url.Parse(s); err == nil && s != "" && self[pageKey(u)] {
			return true
		}
	}
	return false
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
		return []Offer{p.offer(o)}
	}
	var out []Offer
	for _, c := range p.Objects(o, "offers") {
		out = append(out, p.offer(c))
	}
	if len(out) > 0 {
		return out
	}
	one := p.offer(o)
	if one.Price == nil {
		cur := p.currency(o)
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

func (p *Page) offer(o Object) Offer {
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
	out.Price, out.VATIncluded = p.price(o)
	return out
}

// price reads the price an ordinary customer pays now, and whether VAT is in it.
func (p *Page) price(o Object) (*shop.Money, *bool) {
	cur := p.currency(o)
	direct := positive(p.money(o["price"], cur))
	vat := boolean(o["valueAddedTaxIncluded"])

	var chosen *shop.Money
	var chosenVAT *bool
	for _, s := range p.Objects(o, "priceSpecification") {
		if s.Is("DeliveryChargeSpecification", "PaymentChargeSpecification") || !ordinaryPrice(s) {
			continue
		}
		specCur := p.currency(s)
		if s.Text("priceCurrency") == "" {
			specCur = cur
		}
		m := positive(p.money(s["price"], specCur))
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

// currency returns the currency o states. Without one, a .dk shop means DKK, and
// for others it is "".
func (p *Page) currency(o Object) string {
	for _, key := range []string{"priceCurrency", "currency"} {
		s := o.Text(key)
		if currencyCode.MatchString(s) {
			return strings.ToUpper(s)
		}
		if c := currencyIn(s); c != "" {
			return c
		}
	}
	if strings.HasSuffix(strings.ToLower(p.URL.Hostname()), ".dk") {
		return "DKK"
	}
	return ""
}

// money reads an amount that should be in machine form, but may be written for
// people. It returns nil if it cannot be read or has no currency.
func (p *Page) money(v any, currency string) *shop.Money {
	for _, v := range list(v) {
		s := scalar(v)
		m, err := ParseDecimal(s, currency)
		if err != nil {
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
			if m := p.money(v, p.currency(r)); m != nil {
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
	cur := p.currency(Object{"priceCurrency": p.Meta("product:sale_price:currency", "product:price:currency", "og:price:currency")})
	price := positive(p.money(p.Meta("product:sale_price:amount", "product:price:amount", "og:price:amount"), cur))
	out.shipping = positive(p.money(p.Meta("product:shipping_cost:amount"), p.currency(Object{"priceCurrency": p.Meta("product:shipping_cost:currency")})))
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
// shop's own link, or if there is none, the page's with "#variant=<ID>" added. If there is a product but no price, or only a name, the error is
// shop.ErrPartial; if there is not even a name, it is shop.ErrNotProduct.
func (p *Page) ShopProduct() (shop.Product, error) {
	src, found := p.Product()
	og := p.OpenGraph()
	if !found {
		if src = og; len(p.Products()) > 0 {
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
		URL: p.Canonical().String(), Name: src.Name, Brand: src.Brand, Image: src.Image,
		EAN: src.EAN, MPN: src.MPN, VATIncluded: true, Stock: shop.StockUnknown,
	}

	offers := src.Offers
	if len(offers) == 0 {
		offers = og.Offers
	}
	if variants := p.identify(variantsOf(src)); len(variants) > 0 {
		v, ok := p.chosen(variants)
		if !ok {
			// The address can name a variant that is gone.
			out.URL = withoutFragment(out.URL)
			named := distinct(variants, func(v Product) string { return variantName(src.Name, v.Name) })
			for _, v := range variants {
				name := variantName(src.Name, v.Name)
				if !named {
					name = strings.TrimSpace(name + " (" + v.id + ")")
				}
				o, _ := mainOffer(v.Offers)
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
// variant as an offer with its own link or SKU. One variant is no choice, but it is
// returned if it is all a group has.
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
	if len(src.Offers) < 2 {
		return nil
	}
	seen := map[string]bool{}
	var out []Product
	for _, o := range src.Offers {
		key := firstNonEmpty(o.SKU, o.URL)
		if key == "" || seen[key] {
			return nil // several offers for the same thing
		}
		seen[key] = true
		out = append(out, Product{Name: firstNonEmpty(o.Name, o.SKU), URL: cleanString(o.URL), SKU: o.SKU, MPN: o.MPN, EAN: o.EAN, Offers: []Offer{o}})
	}
	return out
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
	return only(variants, func(v Product) bool {
		id, ok := strings.CutPrefix(p.URL.Fragment, variantKey)
		return ok && id == v.id
	}, func(v Product) bool {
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
	}, func(v Product) bool {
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
		if c := strings.ToLower(o.Condition); !strings.HasPrefix(c, "used") && !strings.HasPrefix(c, "refurbished") && !strings.HasPrefix(c, "damaged") {
			r += 4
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
