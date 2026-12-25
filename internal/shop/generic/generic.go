// Package generic reads product pages from any shop that has standard product data:
// JSON-LD first, then microdata, then the product tags made for Facebook. It must be
// the last connector in the registry, since it handles every link.
//
// # Shop IDs
//
// One Connector stands for many shops. Its own ID is "web", which is only the name of
// the reader. A Product it returns has the ID of the shop, made from the host of the
// page after redirects: "web:let-elektronik.dk" for www.let-elektronik.dk. That is the
// ID to store, group orders by and attach a shipping rule to. ShopName turns it into a
// name to show.
//
// To read such a product again, find the connector by the product's link, with
// Registry.For. Registry.ByID does not know the IDs of single shops.
//
// A shortened link that leads to a shop with its own connector, such as Proshop, ends
// up here too, since the link does not show where it goes. The caller can tell by the
// product's URL, which another connector handles.
//
// # Prices
//
// Prices count as including Danish VAT unless the page says otherwise, as shops that
// sell to consumers must show them that way. A shop outside the EU is an exception
// this package cannot see.
//
// # Variants
//
// A page that offers several variants gives the list and no price, unless the link
// chooses one. See extract.Page.ShopProduct for how links to variants are made.
package generic

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/extract"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// ID is the ID of the Connector, not of any shop.
const ID = "web"

const prefix = ID + ":"

// ShopID returns the ID of the shop that u belongs to, such as "web:example.dk".
func ShopID(u *url.URL) string {
	return prefix + strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// ShopName returns the name to show for an ID made by ShopID, which is the host, and
// whether id is one.
func ShopName(id string) (string, bool) { return strings.CutPrefix(id, prefix) }

// Connector reads any shop.
type Connector struct{ client *fetch.Client }

// New returns a Connector that fetches with client.
func New(client *fetch.Client) *Connector { return &Connector{client: client} }

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "Other shops" }
func (*Connector) Group() shop.Group { return shop.GroupCompare }

// Handles accepts every web link.
func (*Connector) Handles(u *url.URL) bool {
	return (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != ""
}

// Read returns the product at u. The error is shop.ErrNotProduct if the page has no
// product data or lists several products, and shop.ErrPartial if there is a product
// but no price. Some shops answer programs with status 429 or 503 every time, which
// gives a *fetch.BackoffError and not shop.ErrBlocked.
func (c *Connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	res, err := c.client.Get(ctx, u.String())
	if err != nil {
		return shop.Product{}, err
	}
	if res.ContentType != "" && !strings.Contains(res.ContentType, "html") {
		return shop.Product{}, shop.ErrNotProduct
	}
	at := *res.URL
	if at.Fragment == "" {
		// Like a browser, keep the fragment through a redirect. It can choose a variant.
		at.Fragment, at.RawFragment = u.Fragment, u.RawFragment
	}
	page, err := extract.Parse(res.Body, &at)
	if err != nil {
		return shop.Product{}, err
	}
	if !aboutProduct(page) {
		return shop.Product{}, shop.ErrNotProduct
	}
	p, err := page.ShopProduct()
	p.ShopID, p.FetchedAt = ShopID(res.URL), time.Now()
	return p, err
}

// aboutProduct reports whether the page says that it shows one product. A title and a
// picture are not enough, since front pages and articles have them too.
func aboutProduct(p *extract.Page) bool {
	if _, ok := p.Product(); ok {
		return true
	}
	// The type is "product", or by mistake "og:product" as at coolshop.dk.
	kind := strings.ToLower(p.Meta("og:type"))
	return strings.TrimPrefix(kind, "og:") == "product" || len(p.Products()) == 0 && len(p.OpenGraph().Offers) > 0
}
