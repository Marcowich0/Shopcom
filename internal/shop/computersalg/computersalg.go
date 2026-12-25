// Package computersalg reads product pages from CS Megastore, which used to be called
// Computersalg, and searches the shop. computersalg.dk now redirects to
// csmegastore.dk with the same product numbers, so links to both are one shop and one
// product.
//
// Product pages have microdata with everything but the right shipping.
//
// # Shipping
//
// The microdata and the line "Total inkl. fragt" give the cheapest way to get the
// product, which is a parcel locker. The page also lists every choice with its fee;
// Product.Shipping is the cheapest that comes to the door. An IronWolf drive, for
// example, is free to a locker and 9 kr. to the door. The fees differ between products
// and the shop publishes no general rule ("Vi har individuelle fragtpriser på vores
// varer"), so there is no DefaultShipping.
//
// # Barcodes
//
// A product can be known under several barcodes, which the page lists. The first one is
// sometimes the shop's own, starting with 2. A search for one of the others returns the
// product with that one.
package computersalg

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/Marcowich0/Shopcom/internal/extract"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/lookup"
)

// ID is the shop's ID.
const ID = "computersalg"

const site = "https://www.csmegastore.dk"

// Connector reads and searches CS Megastore.
type Connector struct{ client *fetch.Client }

// New returns a Connector that fetches with client.
func New(client *fetch.Client) *Connector { return &Connector{client: client} }

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "CS Megastore" }
func (*Connector) Group() shop.Group { return shop.GroupCompare }

var productPath = regexp.MustCompile(`^/i/(\d+)(?:/[^/]*)?/?$`)

func productID(u *url.URL) string {
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "csmegastore.dk", "computersalg.dk":
	default:
		return ""
	}
	if m := productPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

// Handles accepts links to a product under both names of the shop.
func (*Connector) Handles(u *url.URL) bool { return productID(u) != "" }

// Read returns the product at u.
func (c *Connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	p, _, err := c.read(ctx, u)
	return p, err
}

// read also returns every barcode the shop knows the product under.
func (c *Connector) read(ctx context.Context, u *url.URL) (shop.Product, []string, error) {
	id := productID(u)
	if id == "" {
		return shop.Product{}, nil, shop.ErrNotProduct
	}
	res, err := c.client.Get(ctx, site+u.EscapedPath())
	if err != nil {
		return shop.Product{}, nil, err
	}
	if productID(res.URL) != id {
		return shop.Product{}, nil, shop.ErrNotFound // sent on to a category
	}
	page, err := extract.Parse(res.Body, res.URL)
	if err != nil {
		return shop.Product{}, nil, err
	}
	if _, ok := page.Product(); !ok {
		return shop.Product{}, nil, shop.ErrNotProduct
	}
	p, err := page.ShopProduct()
	p.ShopID, p.FetchedAt = ID, time.Now()
	if link, e := url.Parse(p.URL); e != nil || productID(link) != id {
		p.URL = site + res.URL.EscapedPath()
	}
	codes := barcodes(page)
	if p.EAN == "" && len(codes) > 0 {
		p.EAN = codes[0]
	}
	if fee := homeDelivery(page); fee != nil {
		p.Shipping = fee
	} else if fee := cheapest(page, p.Price); fee != nil {
		p.Shipping = fee
	}
	if d := delivery(page); d != "" {
		p.Delivery = d
	}
	return p, codes, err
}

// barcodes reads the table of numbers the product is known under.
func barcodes(page *extract.Page) []string {
	var out []string
	for _, row := range page.Find(func(n *html.Node) bool { return n.DataAtom == atom.Tr }) {
		cells := extract.Find(row, func(n *html.Node) bool { return n.DataAtom == atom.Td })
		if len(cells) != 2 {
			continue
		}
		switch extract.Text(cells[0]) {
		case "EAN:", "UPC:":
			out = append(out, extract.Text(cells[1]))
		}
	}
	return out
}

var (
	toTheDoor = regexp.MustCompile(`(?i)hjemmelevering|hoveddør|til døren|med omdeling|kantsten`)
	total     = regexp.MustCompile(`Total inkl\. fragt\s+([0-9.]+(?:,[0-9]+)?)`)
	remote    = regexp.MustCompile(`Fjernlager \(([0-9][^)]{0,30})\)`)
)

// homeDelivery returns the fee of the cheapest choice that comes to the door, or nil.
func homeDelivery(page *extract.Page) *shop.Money {
	var best *shop.Money
	for _, option := range page.Find(class("shipv5box__option")) {
		names, prices := extract.Find(option, class("shipv5box__name")), extract.Find(option, class("shipv5box__price"))
		if len(names) == 0 || len(prices) == 0 || !toTheDoor.MatchString(extract.Text(names[0])) {
			continue
		}
		text := extract.Text(prices[0])
		fee, err := extract.ParsePrice(text, "DKK")
		if strings.EqualFold(text, "Fri fragt") {
			fee, err = shop.Money{Currency: "DKK"}, nil
		}
		if err == nil && (best == nil || fee.Minor < best.Minor) {
			best = &fee
		}
	}
	return best
}

// cheapest returns the shipping in the total for one unit, or nil.
func cheapest(page *extract.Page, price *shop.Money) *shop.Money {
	m := total.FindStringSubmatch(page.Text())
	if m == nil || price == nil {
		return nil
	}
	sum, err := extract.ParsePrice(m[1], price.Currency)
	if err != nil || sum.Minor < price.Minor {
		return nil
	}
	return &shop.Money{Minor: sum.Minor - price.Minor, Currency: price.Currency}
}

// delivery returns the time for products sent from a supplier, such as "3-5 hverdage",
// which the microdata has wrong.
func delivery(page *extract.Page) string {
	if m := remote.FindStringSubmatch(page.Text()); m != nil {
		return m[1]
	}
	return ""
}

func class(name string) func(*html.Node) bool {
	return func(n *html.Node) bool { return extract.HasClass(n, name) }
}

// Search looks for q.
func (c *Connector) Search(ctx context.Context, q shop.Query) ([]shop.Product, error) {
	want, _ := match.Barcode(q.EAN)
	read := func(ctx context.Context, r lookup.Candidate) (shop.Product, error) {
		u, err := url.Parse(r.URL)
		if err != nil {
			return shop.Product{}, shop.ErrNotProduct
		}
		p, codes, err := c.read(ctx, u)
		for _, code := range codes {
			if have, ok := match.Barcode(code); ok && have == want {
				p.EAN = code
				break
			}
		}
		return p, err
	}
	return lookup.Find(ctx, q, lookup.Queries(q), lookup.Shop{List: c.list, Read: read})
}

func (c *Connector) list(ctx context.Context, text string) ([]lookup.Candidate, error) {
	res, err := c.client.Get(ctx, site+"/l/0/s?"+url.Values{"sq": {text}}.Encode())
	if err != nil {
		return nil, err
	}
	page, err := extract.Parse(res.Body, res.URL)
	if err != nil {
		return nil, err
	}
	var out []lookup.Candidate
	for _, card := range page.Find(class("m-product-card")) {
		if r, ok := result(page, card); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// result reads one product card. The part number is in a span with the odd attribute
// itemprop="sku<part number>".
func result(page *extract.Page, card *html.Node) (lookup.Candidate, bool) {
	var r lookup.Candidate
	for _, a := range extract.Find(card, func(n *html.Node) bool { return n.DataAtom == atom.A }) {
		if u, err := page.URL.Parse(extract.Attr(a, "href")); err == nil && productID(u) != "" {
			r.ID, r.URL = productID(u), u.String()
			break
		}
	}
	for _, n := range extract.Find(card, class("m-product-card__name")) {
		r.Name = extract.Text(n)
	}
	for _, n := range extract.Find(card, func(n *html.Node) bool { return strings.HasPrefix(extract.Attr(n, "itemprop"), "sku") }) {
		r.MPN = extract.Text(n)
	}
	return r, r.ID != "" && r.Name != ""
}
