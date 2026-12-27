//go:build e2e

// Package fakeshops replaces the internet with a handful of built-in products, for the
// browser tests and for working on the web app without a network. It is only compiled
// with the tag e2e, so an ordinary build cannot contain it.
//
// The products are real ones with plausible prices. The answers are always the same,
// except that the mouse at Proshop gets cheaper when it is read again. Links that work:
//
//   - https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance/2773177: also at
//     Computersalg and Power. Together with the smart plug it reaches free shipping.
//   - https://www.power.dk/smart-home/tp-link-tapo-p110/p-1580321/
//   - https://www.csmegastore.dk/i/9150907/ironwolf-8tb: out of stock at Proshop
//   - https://dk.farnell.com/mean-well/uhp-350-24/power-supply/dp/3002717: no price
//     without a key, found at Computersalg, and AV-Cables cannot be reached
//   - https://www.proshop.dk/Mus/Logitech-MX-Master-3S/3080911
//   - https://www.av-cables.dk/products/usb-c-kabel-2m: a similar cable to confirm
//   - https://www.proshop.dk/Raspberry-Pi/Raspberry-Pi-5-16GB/3322840: sold out
//   - https://eu.store.bambulab.com/products/pla-basic-filament: has variants
//   - https://www.aliexpress.com/item/1005009244465273.html: name and picture only
//   - https://www.let-elektronik.dk/shop/bme280: a shop without its own connector
//   - https://www.elgiganten.dk/product/anything: blocks programs
package fakeshops

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/currency"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
)

const (
	readTime   = 250 * time.Millisecond
	searchTime = 900 * time.Millisecond

	farnell = "farnell"
	blocked = "elgiganten.dk"
)

// Internet returns the fake shops, and a fake reader of mails. The arguments return the
// stored API keys; any will do.
func Internet(farnellKey, anthropicKey func() string) app.Internet {
	searching := func(id, name string, hosts ...string) shop.Connector {
		return searcher{&connector{id: id, name: name, group: shop.GroupCompare, hosts: hosts}}
	}
	fixed := func(fee, freeFrom int64) shop.ShippingRule {
		return shop.ShippingRule{Fee: *dkk(fee), FreeFrom: dkk(freeFrom)}
	}
	return app.Internet{
		Shops: shop.NewRegistry(
			searching("proshop", "Proshop", "proshop.dk"),
			searching("power", "Power", "power.dk"),
			searching("computersalg", "Computersalg", "computersalg.dk", "csmegastore.dk"),
			searching("avcables", "AV-Cables", "av-cables.dk"),
			&connector{id: "bambulab", name: "Bambu Lab", group: shop.GroupBambuLab, hosts: []string{"eu.store.bambulab.com"}},
			&connector{id: "aliexpress", name: "AliExpress", group: shop.GroupAliExpress, hosts: []string{"aliexpress.com"}},
			searcher{&connector{id: farnell, name: "Farnell", group: shop.GroupCompare, hosts: []string{"farnell.com", "dk.farnell.com"}, key: farnellKey}},
			&connector{id: generic.ID, name: "Other shops", group: shop.GroupCompare},
		),
		Get:   picture,
		Rates: func(context.Context) (currency.Rates, error) { return rates, nil },
		Shipping: map[string]shop.ShippingRule{
			"power":        fixed(39_00, 499_00),
			"computersalg": fixed(49_00, 400_00),
			"bambulab":     {Fee: shop.Money{Minor: 10_00, Currency: "EUR"}, FreeFrom: &shop.Money{Minor: 55_00, Currency: "EUR"}, Unconfirmed: true},
		},
		Keys:     map[string]string{farnell: farnell},
		ReadMail: mailReader(anthropicKey),
	}
}

var rates = currency.Rates{Date: "2026-12-23", PerEUR: map[string]string{"DKK": "7.4604", "USD": "1.1032", "SEK": "10.9180", "GBP": "0.8421"}}

func dkk(minor int64) *shop.Money { return &shop.Money{Minor: minor, Currency: "DKK"} }

// connector plays one shop.
type connector struct {
	id, name string
	group    shop.Group
	hosts    []string // none means every host
	key      func() string

	mu    sync.Mutex
	reads map[string]int
}

func (c *connector) ID() string        { return c.id }
func (c *connector) Name() string      { return c.name }
func (c *connector) Group() shop.Group { return c.group }

func (c *connector) Handles(u *url.URL) bool {
	host := strings.TrimPrefix(u.Hostname(), "www.")
	for _, h := range c.hosts {
		if h == host {
			return true
		}
	}
	return len(c.hosts) == 0
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	if err := wait(ctx, readTime); err != nil {
		return shop.Product{}, err
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	if host == blocked {
		return shop.Product{}, shop.ErrBlocked
	}
	for _, p := range catalog {
		if p.shop == c.id && sameProduct(p.url, u) {
			return c.show(p, u)
		}
	}
	if len(c.hosts) == 0 {
		return shop.Product{}, shop.ErrNotProduct
	}
	return shop.Product{}, shop.ErrNotFound
}

// sameProduct compares the numbers in two links, or the paths if there are none, so
// that parameters and the text in a link do not matter.
func sameProduct(a string, b *url.URL) bool {
	u, err := url.Parse(a)
	return err == nil && strings.TrimSuffix(u.Path, "/") == strings.TrimSuffix(b.Path, "/")
}

func (c *connector) show(p product, u *url.URL) (shop.Product, error) {
	c.mu.Lock()
	if c.reads == nil {
		c.reads = map[string]int{}
	}
	c.reads[p.url]++
	reads := c.reads[p.url]
	c.mu.Unlock()

	out := shop.Product{
		ShopID: c.id, URL: p.url, Name: p.name, Brand: p.brand, Image: p.image, VATIncluded: true, Stock: p.stock,
		Delivery: p.delivery, EAN: p.ean, MPN: p.mpn, FetchedAt: time.Now(),
	}
	if c.id == generic.ID {
		out.ShopID = generic.ShopID(u)
	}
	if p.price > 0 {
		out.Price = dkk(p.price)
	}
	if p.later > 0 && reads > 1 {
		out.Price = dkk(p.later)
	}
	if p.shipping > 0 {
		out.Shipping = dkk(p.shipping)
	}
	if c.key != nil {
		if out.VATIncluded = false; c.key() == "" {
			out.Price, out.Shipping, out.Stock, out.Name = nil, nil, shop.StockUnknown, p.brand+" "+p.mpn
			return out, errors.Join(shop.ErrPartial, shop.ErrNeedsKey)
		}
	}
	if len(p.variants) > 0 {
		id := u.Query().Get("id")
		for _, v := range p.variants {
			v.URL = p.url + "?id=" + v.ID
			if v.ID == id {
				out.URL, out.Variant, out.Price, out.Stock, out.Image, out.EAN, out.MPN = v.URL, v.Name, v.Price, v.Stock, v.Image, v.EAN, v.MPN
				out.Variants = nil
				return out, nil
			}
			out.Variants = append(out.Variants, v)
		}
		return out, nil
	}
	if out.Price == nil {
		return out, shop.ErrPartial
	}
	return out, nil
}

// searcher is a connector that can also search.
type searcher struct{ *connector }

func (s searcher) Search(ctx context.Context, q shop.Query) ([]shop.Product, error) {
	if s.key != nil && s.key() == "" {
		return nil, shop.ErrNeedsKey
	}
	if err := wait(ctx, searchTime); err != nil {
		return nil, err
	}
	if s.id == "avcables" && q.Brand == "Mean Well" {
		return nil, errors.New("connection refused")
	}
	var out []shop.Product
	for _, p := range catalog {
		if p.shop != s.id {
			continue
		}
		u, err := url.Parse(p.url)
		if err != nil {
			return nil, err
		}
		found := shop.Product{Name: p.name, Brand: p.brand, EAN: p.ean, MPN: p.mpn}
		if match.Compare(q, found).Verdict == match.Different {
			continue
		}
		if found, err = s.show(p, u); err != nil {
			return nil, err
		}
		out = append(out, found)
	}
	return out, nil
}
