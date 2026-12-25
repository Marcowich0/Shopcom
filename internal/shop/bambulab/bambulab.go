// Package bambulab reads product pages from Bambu Lab's EU store.
//
// A product usually has many variants, such as 43 for PLA Basic. A link without one
// gives the list in Product.Variants and no price. Every variant has its own link,
// "?id=<number>", and reading that link gives the variant's price.
//
// # Price in Denmark
//
// The listed prices include German VAT. The store's help page says that Danish VAT
// is charged instead when the parcel goes to Denmark, so the price at checkout is
// about 5% higher. Read returns the Danish price, in EUR, with VATIncluded true: a
// page that says 19.99 gives 21.00.
//
// Source, read 2026-12-25: https://eu.store.bambulab.com/a/faq, "Prices listed on the
// product pages now include the applicable value-added tax rate for Germany […]. For
// customers outside of Germany, the value-added tax rate displayed at checkout will
// be adjusted based on the shipping country."
//
// The price is for one unit. The store sometimes gives a discount for several rolls
// of filament, mixed freely, which is not included.
package bambulab

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/extract"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// ID is the shop's ID.
const ID = "bambulab"

const store = "https://eu.store.bambulab.com/products/"

// VAT rates in percent.
const (
	germanVAT = 19
	danishVAT = 25
)

// DefaultShipping is what the store charges for home delivery in Denmark.
//
// Printers, AMS units and the Smoke Purifier never ship free and cost more, so the
// rule is too low for them.
//
// The limit is on every product page: "Free Shipping over €55 (most EU countries)".
// The fee is only on the shipping policy, which robots.txt keeps programs away from.
// It was read as a search engine shows it: "Denmark: purchases under €55: €10".
var DefaultShipping = shop.ShippingRule{
	Fee:         shop.Money{Minor: 10_00, Currency: "EUR"},
	FreeFrom:    &shop.Money{Minor: 55_00, Currency: "EUR"},
	Unconfirmed: true,
	Source:      "https://eu.store.bambulab.com/policies/shipping-policy",
	Checked:     "2026-12-25",
}

// Connector reads the EU store.
type Connector struct{ client *fetch.Client }

// New returns a Connector that fetches with client.
func New(client *fetch.Client) *Connector { return &Connector{client: client} }

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "Bambu Lab" }
func (*Connector) Group() shop.Group { return shop.GroupBambuLab }

var productPath = regexp.MustCompile(`/products/([A-Za-z0-9][A-Za-z0-9_-]*)/?$`)

// Handles accepts product links to any of the regional stores. Read always asks the
// EU store, where the products have the same names.
func (*Connector) Handles(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	return (host == "store.bambulab.com" || strings.HasSuffix(host, ".store.bambulab.com")) &&
		productPath.MatchString(u.Path)
}

// Read returns the variant that u points at, or the list of variants if u does not
// name one or names one that is no longer sold.
func (c *Connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	m := productPath.FindStringSubmatch(u.Path)
	if m == nil {
		return shop.Product{}, shop.ErrNotProduct
	}
	link := store + m[1]
	// The store used to run on Shopify, and old links say "variant".
	for _, key := range []string{"id", "variant"} {
		if id := u.Query().Get(key); id != "" {
			link += "?" + url.Values{"id": {id}}.Encode()
			break
		}
	}
	res, err := c.client.Get(ctx, link)
	if err != nil {
		return shop.Product{}, err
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
	p.Price = inDenmark(p.Price)
	for i := range p.Variants {
		p.Variants[i].Price = inDenmark(p.Variants[i].Price)
	}
	return p, err
}

// inDenmark replaces the German VAT in a listed price with Danish VAT.
func inDenmark(m *shop.Money) *shop.Money {
	if m == nil {
		return nil
	}
	const from, to = 100 + germanVAT, 100 + danishVAT
	return &shop.Money{Minor: (m.Minor*to + from/2) / from, Currency: m.Currency}
}
