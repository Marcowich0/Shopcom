// Package farnell reads products from Farnell's Danish store through its official
// Product Search API, which needs a key.
//
// Farnell's product pages refuse programs, so they are never requested. A link has the
// brand and the manufacturer's part number in it, and Read returns those whatever else
// happens:
//
//   - Without a key the error is both shop.ErrPartial and shop.ErrNeedsKey: the item
//     can be made, and the other shops searched for the part number.
//   - If the key is refused, the error is shop.ErrKeyRefused. If the key has been used
//     too often it is a *fetch.BackoffError, and nothing is asked until that time. For
//     other failures it is the error from package fetch. None of them is
//     shop.ErrPartial, so that a price that was read earlier is not taken to be gone.
//
// A part number in a link is written with dashes for other separators, so "0001.1001"
// becomes "0001-1001". Then the other shops do not match it until Marc corrects it, or
// there is a key.
//
// The code for the API is written from its documentation and has never been run with a
// key: https://partner.element14.com/docs/Product_Search_API_REST__Description
//
// Prices are in DKK without VAT, so VATIncluded is false.
package farnell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/extract"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// ID is the shop's ID.
const ID = "farnell"

const (
	apiHost    = "api.element14.com"
	api        = "https://" + apiHost + "/catalog/products"
	store      = "dk.farnell.com"
	currency   = "DKK"
	maxResults = 5
)

// How long a key is left alone when it is over a limit. The API has one per second and
// one per day, and does not say when they end.
const (
	pauseSecond = time.Minute
	pauseDay    = time.Hour
)

// Connector reads Farnell.
type Connector struct {
	client *fetch.Client
	key    func() string

	mu sync.Mutex
	// tired is the key that is over its limit, until rested.
	tired  string
	rested time.Time
}

// New returns a Connector. key is called for each request, so that the key can change
// while the app runs. It returns "" when there is none.
func New(client *fetch.Client, key func() string) *Connector {
	return &Connector{client: client, key: key}
}

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "Farnell" }
func (*Connector) Group() shop.Group { return shop.GroupCompare }

// Handles accepts product links to Farnell in any country. Read uses the Danish store,
// where the order codes are the same.
func (*Connector) Handles(u *url.URL) bool {
	_, ok := parseLink(u)
	return ok
}

// Read returns the product at u. See the package comment for what it returns without
// a key.
func (c *Connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	l, ok := parseLink(u)
	if !ok {
		return shop.Product{}, shop.ErrNotProduct
	}
	out := shop.Product{
		ShopID: ID, URL: "https://" + store + l.Path, Name: strings.TrimSpace(l.Brand + " " + l.MPN),
		Brand: l.Brand, MPN: l.MPN, Stock: shop.StockUnknown, FetchedAt: time.Now(),
	}
	found, err := c.query(ctx, "id:"+l.Code)
	if errors.Is(err, errNoKey) && l.MPN != "" {
		return out, fmt.Errorf("%w: %w", shop.ErrPartial, err)
	}
	if err != nil {
		return out, err
	}
	for _, f := range found {
		if !strings.EqualFold(f.SKU, l.Code) {
			continue
		}
		p := f.product()
		p.URL = out.URL
		if p.Brand == "" {
			p.Brand = out.Brand
		}
		if p.MPN == "" {
			p.MPN = out.MPN
		}
		if p.Price == nil {
			return p, shop.ErrPartial
		}
		return p, nil
	}
	return out, shop.ErrNotFound
}

// Search finds products by part number, which is all that can be searched exactly.
// Without a key the error is shop.ErrNeedsKey.
func (c *Connector) Search(ctx context.Context, q shop.Query) ([]shop.Product, error) {
	mpn := strings.TrimSpace(q.MPN)
	if mpn == "" {
		return nil, nil
	}
	found, err := c.query(ctx, "manuPartNum:"+mpn)
	if err != nil {
		return nil, err
	}
	var out []shop.Product
	for _, f := range found {
		if f.SKU == "" {
			continue
		}
		if out = append(out, f.product()); len(out) == maxResults {
			break
		}
	}
	return out, nil
}

var errNoKey = fmt.Errorf("Farnell: %w", shop.ErrNeedsKey)

// query asks the API. No error it returns holds the key, which is in the address:
// package fetch leaves the query string out of its errors, and an error page, which
// could repeat it, is not passed on.
func (c *Connector) query(ctx context.Context, term string) ([]item, error) {
	key := strings.TrimSpace(c.key())
	if key == "" {
		return nil, errNoKey
	}
	if err := c.pause(key); err != nil {
		return nil, err
	}
	res, err := c.client.Get(ctx, api+"?"+url.Values{
		"callInfo.responseDataFormat":     {"JSON"},
		"callInfo.apiKey":                 {key},
		"storeInfo.id":                    {store},
		"term":                            {term},
		"resultsSettings.offset":          {"0"},
		"resultsSettings.numberOfResults": {strconv.Itoa(maxResults)},
		"resultsSettings.responseGroup":   {"large"},
	}.Encode(), fetch.Header("Accept", "application/json"), fetch.WithKey())
	var status *fetch.StatusError
	switch {
	case errors.As(err, &status):
		body := strings.ToLower(string(status.Body))
		switch {
		case strings.Contains(body, "over qps"), strings.Contains(body, "per second"):
			return nil, c.tire(key, pauseSecond)
		case strings.Contains(body, "over rate"):
			return nil, c.tire(key, pauseDay)
		case status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden:
			return nil, fmt.Errorf("Farnell: %w", shop.ErrKeyRefused)
		}
		return nil, fmt.Errorf("the Farnell API answered with status %d", status.Code)
	case err != nil:
		return nil, err
	}
	return parse(res.Body)
}

// tire leaves key alone for d.
func (c *Connector) tire(key string, d time.Duration) error {
	c.mu.Lock()
	c.tired, c.rested = key, time.Now().Add(d)
	c.mu.Unlock()
	return c.pause(key)
}

// pause returns an error while key is over its limit. A new key starts afresh.
func (c *Connector) pause(key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if key == c.tired && time.Now().Before(c.rested) {
		return &fetch.BackoffError{Host: apiHost, Until: c.rested}
	}
	return nil
}

// item is a product in the API's answer, with the fields of response group "large".
type item struct {
	SKU         string `json:"sku"`
	DisplayName string `json:"displayName"`
	Status      string `json:"productStatus"`
	Brand       string `json:"brandName"`
	Vendor      string `json:"vendorName"`
	MPN         string `json:"translatedManufacturerPartNumber"`
	// MinimumOrder has this spelling in the API.
	MinimumOrder json.Number `json:"translatedMinimumOrderQuality"`
	PackSize     json.Number `json:"packSize"`
	URL          string      `json:"productURL"`
	Prices       []struct {
		From json.Number `json:"from"`
		Cost json.Number `json:"cost"`
	} `json:"prices"`
	Stock *struct {
		Level    json.Number `json:"level"`
		LeadTime json.Number `json:"leastLeadTime"`
	} `json:"stock"`
	Image *struct {
		Name string `json:"baseName"`
		Path string `json:"vrntPath"`
		URL  string `json:"mainImageURL"`
	} `json:"image"`
}

// parse reads an answer. The products are in an object whose name depends on the kind
// of search: "keywordSearchReturn" in the documentation, and other names ending the
// same way for order codes and part numbers.
func parse(body []byte) ([]item, error) {
	var answer map[string]json.RawMessage
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, errors.New("the Farnell API gave an answer that cannot be read")
	}
	for name, raw := range answer {
		if !strings.HasSuffix(name, "Return") {
			continue
		}
		var result struct {
			Products []item `json:"products"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, errors.New("the Farnell API gave products that cannot be read")
		}
		return result.Products, nil
	}
	return nil, errors.New("the Farnell API gave an answer without a result")
}

func (f item) product() shop.Product {
	p := shop.Product{
		ShopID: ID, URL: f.link(), Name: strings.Join(strings.Fields(f.DisplayName), " "),
		Brand: f.Brand, MPN: f.MPN, Image: f.image(), Stock: shop.StockUnknown, FetchedAt: time.Now(),
	}
	if p.Brand == "" {
		p.Brand = f.Vendor
	}
	if p.Name == "" {
		p.Name = strings.TrimSpace(p.Brand + " " + p.MPN)
	}
	if n := integer(f.PackSize); n > 1 {
		p.Name += fmt.Sprintf(" (pack of %d)", n)
	}
	if f.Stock != nil {
		p.Stock = shop.StockOut
		if integer(f.Stock.Level) > 0 && f.Status != "NO_LONGER_MANUFACTURED" {
			p.Stock = shop.StockIn
		} else if days := integer(f.Stock.LeadTime); days > 0 {
			p.Delivery = fmt.Sprintf("Lead time %d days", days)
		}
	}

	// The price of one unit is that of the lowest step. If the step starts higher, one
	// unit cannot be bought and there is no price: a price per unit would make the
	// buying plan far too cheap.
	least := integer(f.MinimumOrder)
	lowest := int64(-1)
	for _, step := range f.Prices {
		from := integer(step.From)
		if lowest >= 0 && from >= lowest {
			continue
		}
		lowest = from
		p.Price = nil
		if m, err := extract.ParseDecimal(step.Cost.String(), currency); err == nil && m.Minor > 0 {
			p.Price = &m
		}
	}
	if least = max(least, lowest); least > 1 {
		p.Price = nil
		p.Delivery = strings.TrimPrefix(p.Delivery+fmt.Sprintf(", minimum order %d", least), ", ")
	}
	return p
}

// link returns the product's address at the Danish store.
func (f item) link() string {
	if u, err := url.Parse(f.URL); err == nil {
		if l, ok := parseLink(u); ok {
			return "https://" + store + l.Path
		}
	}
	return "https://" + store + "/dp/" + url.PathEscape(f.SKU)
}

// image follows "How to Construct an Image URL" in the documentation.
func (f item) image() string {
	switch {
	case f.Image == nil:
		return ""
	case strings.HasPrefix(f.Image.URL, "https://"):
		return f.Image.URL
	case f.Image.Name == "":
		return ""
	}
	locale := "en_GB"
	if f.Image.Path == "nio/" {
		locale = "en_US"
	}
	return "https://" + store + "/productimages/standard/" + locale + "/" + strings.TrimPrefix(f.Image.Name, "/")
}

// integer reads a whole number, or returns 0.
func integer(n json.Number) int64 {
	v, err := n.Int64()
	if err != nil {
		return 0
	}
	return v
}
