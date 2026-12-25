// Package proshop reads product pages from proshop.dk and searches the shop.
//
// Everything on a product page is in its JSON-LD. The search page is allowed by
// robots.txt as "/?s=". It answers 404 when nothing fits, and when nothing has all the
// words it lists products that have one of them, which is mostly noise.
//
// # Shipping
//
// The page states the cheapest shipping for a private customer ("Billigste fragt
// (privatkunde)"), which JSON-LD repeats. The shop does not publish its fees for home
// delivery or a limit for free shipping: its terms say that both depend on the weight
// and size of the product. There is therefore no DefaultShipping, and
// Product.ShippingUncertain is set.
package proshop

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
const ID = "proshop"

const site = "https://www.proshop.dk"

// Connector reads and searches Proshop.
type Connector struct{ client *fetch.Client }

// New returns a Connector that fetches with client.
func New(client *fetch.Client) *Connector { return &Connector{client: client} }

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "Proshop" }
func (*Connector) Group() shop.Group { return shop.GroupCompare }

// productPath is /<category>/<name>/<number>. A number that ends in d is a used
// product from the shop's own display.
var productPath = regexp.MustCompile(`^/[^/]+/[^/]+/(\d+d?)/?$`)

func productID(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if host != "proshop.dk" && host != "www.proshop.dk" {
		return ""
	}
	if m := productPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

// Handles accepts links to a product.
func (*Connector) Handles(u *url.URL) bool { return productID(u) != "" }

// Read returns the product at u.
func (c *Connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	id := productID(u)
	if id == "" {
		return shop.Product{}, shop.ErrNotProduct
	}
	res, err := c.client.Get(ctx, site+u.EscapedPath())
	if err != nil {
		return shop.Product{}, err
	}
	if productID(res.URL) != id {
		return shop.Product{}, shop.ErrNotFound // sent on to a category
	}
	page, err := extract.Parse(res.Body, res.URL)
	if err != nil {
		return shop.Product{}, err
	}
	if _, ok := page.Product(); !ok {
		return shop.Product{}, shop.ErrNotProduct
	}
	p, err := page.ShopProduct()
	p.ShopID, p.FetchedAt = ID, time.Now()
	p.ShippingUncertain = p.Shipping != nil
	// A used product has the barcode and part number of the new one, so its name must
	// tell them apart. Package match looks for that.
	if strings.HasSuffix(id, "d") && !match.Used(p.Name) {
		p.Name = "Used: " + p.Name
	}
	if link, e := url.Parse(p.URL); e != nil || productID(link) != id {
		p.URL = site + res.URL.EscapedPath()
	}
	return p, err
}

// Search looks for q among the new products.
func (c *Connector) Search(ctx context.Context, q shop.Query) ([]shop.Product, error) {
	return lookup.Find(ctx, q, lookup.Queries(q), lookup.Shop{List: c.list, Read: c.read})
}

func (c *Connector) read(ctx context.Context, r lookup.Candidate) (shop.Product, error) {
	u, err := url.Parse(r.URL)
	if err != nil {
		return shop.Product{}, shop.ErrNotProduct
	}
	return c.Read(ctx, u)
}

func (c *Connector) list(ctx context.Context, text string) ([]lookup.Candidate, error) {
	res, err := c.client.Get(ctx, site+"/?"+url.Values{"s": {text}}.Encode())
	if err != nil {
		return nil, err
	}
	page, err := extract.Parse(res.Body, res.URL)
	if err != nil {
		return nil, err
	}
	var out []lookup.Candidate
	for _, item := range page.Find(func(n *html.Node) bool { return n.DataAtom == atom.Li && extract.HasClass(n, "site-productlist-item") }) {
		if r, ok := result(page, item); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// result reads one product in the result list. The part number is only in the title of
// the picture link, after the name: "Seagate IronWolf - 8TB - ST8000VN002".
func result(page *extract.Page, item *html.Node) (lookup.Candidate, bool) {
	var r lookup.Candidate
	title := ""
	for _, a := range extract.Find(item, func(n *html.Node) bool { return n.DataAtom == atom.A }) {
		u, err := page.URL.Parse(extract.Attr(a, "href"))
		if err != nil || !(&Connector{}).Handles(u) {
			continue
		}
		r.ID, r.URL = productID(u), u.String()
		if t := extract.Attr(a, "title"); t != "" {
			title = t
		}
	}
	for _, h := range extract.Find(item, func(n *html.Node) bool { return n.DataAtom == atom.H2 }) {
		r.Name = extract.Text(h)
	}
	title = strings.Join(strings.Fields(title), " ")
	if r.Name == "" {
		r.Name = title
	} else if mpn, ok := strings.CutPrefix(title, r.Name+" - "); ok {
		r.MPN = mpn
	}
	return r, r.ID != "" && !strings.HasSuffix(r.ID, "d")
}
