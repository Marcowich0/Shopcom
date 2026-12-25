// Package aliexpress reads the name and picture of AliExpress products. The price is
// typed by hand, so Read always returns shop.ErrPartial for a product it found.
//
// The page has no price in it. In a browser, a script asks for the price afterwards,
// with a request that the page signs. A test on 2026-12-25 with an ordinary headless
// Chromium showed the price both times it was tried, but it is left out on purpose:
//
//   - It needs a whole browser in the container, about 300 MB on disk and several
//     hundred MB of memory. Making the signed request without one would be posing as
//     AliExpress' own page.
//   - It can be the wrong price. AliExpress picks one of the choices itself, in the
//     test a pack of three cameras, and the link does not say which one was meant.
package aliexpress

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
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// ID is the shop's ID.
const ID = "aliexpress"

// Connector reads AliExpress.
type Connector struct{ client *fetch.Client }

// New returns a Connector that fetches with client.
func New(client *fetch.Client) *Connector { return &Connector{client: client} }

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "AliExpress" }
func (*Connector) Group() shop.Group { return shop.GroupAliExpress }

// Handles accepts product links on any country's site, and the short links that the
// app and the partner programme make.
func (*Connector) Handles(u *url.URL) bool {
	return onAliExpress(u) && (itemID(u) != "" || isShort(u))
}

func onAliExpress(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"aliexpress.com", "aliexpress.us", "aliexpress.ru"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// isShort reports whether u only redirects to a product: "a.aliexpress.com/_Ab12" or
// "s.click.aliexpress.com/e/_Ab12".
func isShort(u *url.URL) bool {
	switch strings.ToLower(u.Hostname()) {
	case "a.aliexpress.com", "s.click.aliexpress.com":
		return len(u.Path) > 1
	}
	return false
}

var itemPath = regexp.MustCompile(`^/(?:item|i)/(?:[^/]+/)?(\d{6,20})(?:\.html)?/?$`)

// itemID returns the product number in a link, or "". The app's share page has the
// product link in a parameter.
func itemID(u *url.URL) string {
	if m := itemPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	if to, err := url.Parse(u.Query().Get("redirectUrl")); err == nil && onAliExpress(to) {
		if m := itemPath.FindStringSubmatch(to.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

// itemURL is the link to a product on the main site. The country sites do not all
// answer programs, and the product numbers are the same.
func itemURL(id string) string { return "https://www.aliexpress.com/item/" + id + ".html" }

// Read returns the product's name and picture with shop.ErrPartial.
func (c *Connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	link := u.String()
	if id := itemID(u); id != "" {
		link = itemURL(id)
	} else if !isShort(u) {
		return shop.Product{}, shop.ErrNotProduct
	}
	res, err := c.client.Get(ctx, link)
	if err != nil {
		return shop.Product{}, err
	}
	if strings.Contains(res.URL.Path, "punish") || strings.HasPrefix(res.URL.Hostname(), "login.") {
		return shop.Product{}, shop.ErrBlocked
	}
	// A short link has now become a product link, and the number of a product on the
	// American site the one it has everywhere else.
	id := itemID(res.URL)
	if id == "" || !onAliExpress(res.URL) {
		return shop.Product{}, shop.ErrNotProduct
	}
	page, err := extract.Parse(res.Body, res.URL)
	if err != nil {
		return shop.Product{}, err
	}
	og := page.OpenGraph()
	name := cleanName(og.Name)
	if name == "" {
		// The page for a number that is not in use looks the same, with an empty title.
		if hasTitleTag(page) {
			return shop.Product{}, shop.ErrNotFound
		}
		return shop.Product{}, shop.ErrNotProduct
	}
	return shop.Product{
		ShopID: ID, URL: itemURL(id), Name: name, Image: og.Image,
		VATIncluded: true, Stock: shop.StockUnknown, FetchedAt: time.Now(),
	}, shop.ErrPartial
}

func hasTitleTag(p *extract.Page) bool {
	return len(p.Find(func(n *html.Node) bool {
		return n.DataAtom == atom.Meta && extract.Attr(n, "property") == "og:title"
	})) > 0
}

// suffix is what AliExpress adds to a title: " - AliExpress", often with the number
// of a category, as in " - AliExpress 44".
var suffix = regexp.MustCompile(`(?i)\s*[-|–]\s*AliExpress(?:\.com)?(?:\s+\d+)?\s*$`)

func cleanName(title string) string { return strings.TrimSpace(suffix.ReplaceAllString(title, "")) }
