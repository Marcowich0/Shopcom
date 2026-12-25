// Package avcables reads and searches AV-Cables, a Shopify shop, through its official
// interface for automated tools, the catalogue tools of the Universal Commerce Protocol
// (UCP) over MCP. The shop's guide is https://av-cables.dk/agents.md.
//
// # The agent profile
//
// Every call must carry the public address of an agent profile, a small JSON document
// that says what the caller can do; docs/agent-profile.json is one. The shop fetches
// it, and gets to know its address with every call. So the address must not say who is
// asking or name this project, as an address at GitHub would. Without an address the interface answers 422 "Missing profile uri", and product
// pages answer 429 to this app's first request, so nothing can be read. Read then
// returns the name in the link with ErrNoProfile and shop.ErrPartial, and Search
// returns ErrNoProfile.
//
// The guide also tells agents on a server to sign requests with Web Bot Auth. Unsigned
// calls work: Shopify describes signing as the way to higher limits, and it needs a
// Shopify account to register the key. Requests here are therefore few and unsigned.
//
// # What the interface gives
//
// Name, price in øre with VAT, stock, image and the shop's SKU, but no brand and no
// barcode, and a search for a barcode finds nothing. The SKU is the maker's part number
// for some brands, such as Goobay, and the shop's own number for others. So a match is
// only certain when the part number is the SKU and the shop has the product in a
// collection named after the brand.
//
// Products in stock and out of stock are two different searches, whatever the
// documentation says.
package avcables

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/lookup"
)

// ID is the shop's ID.
const ID = "avcables"

const (
	site     = "https://av-cables.dk"
	endpoint = site + "/api/ucp/mcp"
	// results is how many products a search asks for. Each is about 25 kB.
	results = 10
)

// DefaultShipping is what the shop states for home delivery: "Privatpakke Home med
// omdeling – fra 49 kr." Heavy things such as gaming chairs cost up to 199 kr. It states
// no limit for free shipping.
var DefaultShipping = shop.ShippingRule{
	Fee:     shop.Money{Minor: 49_00, Currency: "DKK"},
	Source:  "https://av-cables.dk/policies/shipping-policy",
	Checked: "2026-12-25",
}

// ErrNoProfile means that no agent profile is set. It is a shop.ErrNeedsKey.
var ErrNoProfile = fmt.Errorf("AV-Cables needs the address of an agent profile in SHOPCOM_UCP_PROFILE_URL: %w", shop.ErrNeedsKey)

// Connector reads and searches AV-Cables.
type Connector struct {
	client  *fetch.Client
	profile string
}

// New returns a Connector that fetches with client. profileURL is the public address of
// the agent profile, or empty.
func New(client *fetch.Client, profileURL string) *Connector {
	return &Connector{client: client, profile: strings.TrimSpace(profileURL)}
}

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "AV-Cables" }
func (*Connector) Group() shop.Group { return shop.GroupCompare }

var (
	productPath = regexp.MustCompile(`^(?:/[a-z]{2})?(?:/collections/[^/]+)?/products/([^/]+)/?$`)
	digits      = regexp.MustCompile(`^[0-9]+$`)
)

// handleOf returns the name a product has in its link, or "".
func handleOf(u *url.URL) string {
	if strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") != "av-cables.dk" {
		return ""
	}
	if m := productPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

// Handles accepts links to a product.
func (*Connector) Handles(u *url.URL) bool { return handleOf(u) != "" }

// Read returns the product at u. The interface has no way to ask for a link, so it
// searches for the words in it and takes the product with exactly that link. If the shop
// no longer lists it, the error is shop.ErrNotFound, with what the link itself says.
func (c *Connector) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	handle := handleOf(u)
	if handle == "" {
		return shop.Product{}, shop.ErrNotProduct
	}
	words := strings.ReplaceAll(handle, "-", " ")
	variant := u.Query().Get("variant")
	if !digits.MatchString(variant) {
		variant = ""
	}
	known := shop.Product{
		ShopID: ID, URL: link(handle, variant), Name: words,
		VATIncluded: true, Stock: shop.StockUnknown, FetchedAt: time.Now(),
	}
	if c.profile == "" {
		return known, fmt.Errorf("%w: %w", shop.ErrPartial, ErrNoProfile)
	}
	for _, available := range []bool{true, false} {
		found, err := c.search(ctx, words, available)
		if err != nil {
			return shop.Product{}, err
		}
		for _, p := range found {
			if p.Handle == handle {
				return p.choose(variant)
			}
		}
	}
	known.Stock = shop.StockOut
	return known, fmt.Errorf("%w: AV-Cables does not list %s", shop.ErrNotFound, handle)
}

// Search looks for q among the products in stock.
func (c *Connector) Search(ctx context.Context, q shop.Query) ([]shop.Product, error) {
	if c.profile == "" {
		return nil, ErrNoProfile
	}
	var queries []lookup.Query
	for _, query := range lookup.Queries(q) {
		if query.Kind != lookup.ByBarcode {
			queries = append(queries, query)
		}
	}
	products := map[string]shop.Product{}
	return lookup.Find(ctx, q, queries, lookup.Shop{
		List: func(ctx context.Context, text string) ([]lookup.Candidate, error) {
			found, err := c.search(ctx, text, true)
			if err != nil {
				return nil, err
			}
			var out []lookup.Candidate
			for _, p := range found {
				for _, v := range p.Variants {
					sp := p.product(v)
					if match.SameMPN(q.MPN, v.SKU) {
						sp.MPN = v.SKU
						sp.Brand = p.brand(q.Brand)
					}
					products[v.ID] = sp
					out = append(out, lookup.Candidate{ID: v.ID, URL: sp.URL, Name: strings.TrimSpace(sp.Name + " " + sp.Variant), MPN: sp.MPN})
				}
			}
			return out, nil
		},
		Read: func(_ context.Context, r lookup.Candidate) (shop.Product, error) { return products[r.ID], nil },
	})
}

// product is a product as the interface describes it. Only what is used is here.
type product struct {
	Handle      string  `json:"handle"`
	Title       string  `json:"title"`
	Media       []media `json:"media"`
	Collections []struct {
		Title string `json:"title"`
	} `json:"collections"`
	Variants []variant `json:"variants"`
}

type variant struct {
	ID    string `json:"id"` // "gid://shopify/ProductVariant/57293611172217"
	SKU   string `json:"sku"`
	Title string `json:"title"`
	Price *struct {
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
	} `json:"price"`
	Availability *struct {
		Available bool `json:"available"`
	} `json:"availability"`
	Media []media `json:"media"`
}

type media struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

func (v variant) number() string { return v.ID[strings.LastIndexByte(v.ID, '/')+1:] }

// name is empty for the only variant of a product without choices.
func (v variant) name() string {
	if v.Title == "Default Title" {
		return ""
	}
	return v.Title
}

func (v variant) price() *shop.Money {
	if v.Price == nil || v.Price.Amount <= 0 || v.Price.Currency == "" {
		return nil
	}
	return &shop.Money{Minor: v.Price.Amount, Currency: v.Price.Currency}
}

func (v variant) stock() shop.Stock {
	switch {
	case v.Availability == nil:
		return shop.StockUnknown
	case v.Availability.Available:
		return shop.StockIn
	}
	return shop.StockOut
}

func link(handle, variant string) string {
	s := site + "/products/" + url.PathEscape(handle)
	if variant != "" {
		s += "?variant=" + variant
	}
	return s
}

func image(lists ...[]media) string {
	for _, list := range lists {
		for _, m := range list {
			if m.Type == "image" && strings.HasPrefix(m.URL, "https://") {
				return m.URL
			}
		}
	}
	return ""
}

// product returns p as variant v.
func (p product) product(v variant) shop.Product {
	out := shop.Product{
		ShopID: ID, URL: link(p.Handle, ""), Name: p.Title, Image: image(v.Media, p.Media), Variant: v.name(),
		Price: v.price(), VATIncluded: true, Stock: v.stock(), FetchedAt: time.Now(),
	}
	if len(p.Variants) > 1 {
		out.URL = link(p.Handle, v.number())
	}
	return out
}

// choose returns the variant with the given number, or the only one, or all of them for
// Marc to pick from.
func (p product) choose(number string) (shop.Product, error) {
	for _, v := range p.Variants {
		if len(p.Variants) == 1 || v.number() == number {
			out := p.product(v)
			if out.Price == nil {
				return out, shop.ErrPartial
			}
			return out, nil
		}
	}
	out := shop.Product{
		ShopID: ID, URL: link(p.Handle, ""), Name: p.Title, Image: image(p.Media),
		VATIncluded: true, Stock: shop.StockUnknown, FetchedAt: time.Now(),
	}
	for _, v := range p.Variants {
		out.Variants = append(out.Variants, shop.Variant{
			ID: v.number(), Name: v.name(), URL: link(p.Handle, v.number()), Image: image(v.Media), Price: v.price(), Stock: v.stock(),
		})
	}
	if len(out.Variants) == 0 {
		return out, shop.ErrPartial
	}
	return out, nil
}

// brand returns wanted if the shop has the product in a collection with that name.
func (p product) brand(wanted string) string {
	for _, c := range p.Collections {
		if match.SameBrand(c.Title, wanted) {
			return c.Title
		}
	}
	return ""
}

type object map[string]any

// search calls search_catalog. The filter gives only products that are available, or
// only those that are not.
func (c *Connector) search(ctx context.Context, text string, available bool) ([]product, error) {
	res, err := c.client.PostJSON(ctx, endpoint, object{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": object{"name": "search_catalog", "arguments": object{
			"meta": object{"ucp-agent": object{"profile": c.profile}},
			"catalog": object{
				"query":      text,
				"context":    object{"address_country": "DK", "language": "da", "currency": "DKK"},
				"filters":    object{"available": available},
				"pagination": object{"limit": results},
			},
		}},
	})
	var status *fetch.StatusError
	if errors.As(err, &status) {
		// The reason is in the body, for example that the profile cannot be fetched.
		if _, e := parse(status.Body); e != nil && errors.Is(e, errRefused) {
			return nil, e
		}
	}
	if err != nil {
		return nil, err
	}
	return parse(res.Body)
}

var errRefused = errors.New("AV-Cables refused the call")

func parse(body []byte) ([]product, error) {
	var answer struct {
		Error *struct {
			Message string `json:"message"`
			Data    struct {
				Content string `json:"content"`
			} `json:"data"`
		} `json:"error"`
		Result *struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Structured *struct {
				Products []product `json:"products"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("read the answer from AV-Cables: %w", err)
	}
	switch {
	case answer.Error != nil:
		return nil, fmt.Errorf("%w: %s %s", errRefused, answer.Error.Message, answer.Error.Data.Content)
	case answer.Result == nil:
		return nil, errors.New("the answer from AV-Cables has no result")
	case answer.Result.IsError:
		reason := ""
		if len(answer.Result.Content) > 0 {
			reason = answer.Result.Content[0].Text[:min(300, len(answer.Result.Content[0].Text))]
		}
		return nil, fmt.Errorf("%w: %s", errRefused, reason)
	case answer.Result.Structured == nil:
		return nil, errors.New("the answer from AV-Cables has no products in it")
	}
	return answer.Result.Structured.Products, nil
}
