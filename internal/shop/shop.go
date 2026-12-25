// Package shop holds the types every shop connector shares. It does no I/O.
package shop

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// Money is an amount in minor units (øre, cents) of Currency (ISO 4217).
type Money struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

// Stock is what the shop says about availability.
type Stock string

const (
	StockUnknown Stock = "unknown"
	StockIn      Stock = "in_stock"
	StockOut     Stock = "out_of_stock"
)

// Group decides whether an item is compared across shops or kept on its own.
type Group string

const (
	GroupCompare    Group = "compare"
	GroupBambuLab   Group = "bambulab"
	GroupAliExpress Group = "aliexpress"
)

// Product is one product (or one variant of it) as a shop shows it.
// A nil or empty field means the shop did not say.
type Product struct {
	ShopID string
	// URL is the canonical link, without tracking parameters.
	URL   string
	Name  string
	Brand string
	Image string
	// Price is for one unit. VATIncluded says whether Danish VAT is in it; the same
	// goes for QuantityPrices and Shipping.
	Price       *Money
	VATIncluded bool
	// Listed is the price exactly as the shop shows it, when Price was made from it,
	// and otherwise nil. VATConverted means that another country's VAT was replaced by
	// Danish VAT, here and in Variants.
	Listed       *Money
	VATConverted bool
	// QuantityPrices are the prices per unit when more than one is bought, by rising
	// From. It is empty if there is no discount.
	QuantityPrices []QuantityPrice
	Stock          Stock
	// Delivery is the shop's own wording, such as "1-2 hverdage".
	Delivery string
	// EAN is digits only, exactly as the shop shows it. Package match decides
	// whether it can be trusted.
	EAN string
	MPN string
	// Shipping is the delivery fee stated on the page for one unit.
	Shipping *Money
	// ShippingUncertain means that the page only states the cheapest delivery, or does
	// not say which kind it is, so home delivery can cost more than Shipping.
	ShippingUncertain bool
	// NoShippingRule means that the shop's published shipping rule leaves this product
	// out. Its shipping is not known unless Shipping says so.
	NoShippingRule bool
	// Variant names the chosen variant. Variants lists the choices when Marc has
	// to pick one; Price is then nil.
	Variant   string
	Variants  []Variant
	FetchedAt time.Time
}

// Variant is one choice on a product page, such as a colour.
type Variant struct {
	ID    string
	Name  string
	URL   string
	Image string
	// Price, Listed and QuantityPrices are as in Product.
	Price          *Money
	Listed         *Money
	QuantityPrices []QuantityPrice
	Stock          Stock
	EAN            string
	MPN            string
}

// QuantityPrice is the price per unit when at least From are bought.
type QuantityPrice struct {
	From  int   `json:"from"`
	Price Money `json:"price"`
}

// Query is what is known about a product when looking for it at another shop.
type Query struct {
	EAN   string
	Brand string
	MPN   string
	Name  string
}

// Connector reads product pages from one shop.
type Connector interface {
	ID() string
	Name() string
	Group() Group
	// Handles reports whether u is a product link this connector can read.
	Handles(u *url.URL) bool
	// Read returns the product at u. It may return a partly filled Product
	// together with ErrPartial when only some fields could be found.
	Read(ctx context.Context, u *url.URL) (Product, error)
}

// Searcher is a Connector that can also look for a product. The results are
// candidates, already read far enough to have identifiers and a price where the
// shop has them; package match judges them. Results are capped to a few.
type Searcher interface {
	Connector
	Search(ctx context.Context, q Query) ([]Product, error)
}

var (
	// ErrPartial means the page did not give everything; the Product returned
	// with it holds what was found, and the rest is typed by hand.
	ErrPartial = errors.New("only some product details were found")
	// ErrBlocked means the shop refuses automated requests.
	ErrBlocked = errors.New("the shop does not allow automated requests")
	// ErrNotFound means the product page is gone.
	ErrNotFound = errors.New("the product page was not found")
	// ErrNotProduct means the page has no product data.
	ErrNotProduct = errors.New("no product was found on the page")
	// ErrNeedsKey means the shop only works with an API key.
	ErrNeedsKey = errors.New("the shop needs an API key")
	// ErrKeyRefused means there is an API key, but the shop does not accept it.
	ErrKeyRefused = errors.New("the shop refused the API key")
)

// Registry holds the connectors in order. The first that handles a link wins, so
// the generic reader goes last.
type Registry struct{ connectors []Connector }

// NewRegistry returns a Registry over cs.
func NewRegistry(cs ...Connector) *Registry { return &Registry{connectors: cs} }

// All returns every connector.
func (r *Registry) All() []Connector { return r.connectors }

// For returns the connector that reads u, or nil.
func (r *Registry) For(u *url.URL) Connector {
	for _, c := range r.connectors {
		if c.Handles(u) {
			return c
		}
	}
	return nil
}

// ByID returns the connector with the given ID, or nil.
func (r *Registry) ByID(id string) Connector {
	for _, c := range r.connectors {
		if c.ID() == id {
			return c
		}
	}
	return nil
}

// Searchers returns the connectors that can search.
func (r *Registry) Searchers() []Searcher {
	var out []Searcher
	for _, c := range r.connectors {
		if s, ok := c.(Searcher); ok {
			out = append(out, s)
		}
	}
	return out
}

// MinorDigits returns how many decimals the minor unit of an ISO 4217 currency has:
// 2 for DKK and EUR, 0 for JPY, 3 for KWD.
func MinorDigits(currency string) int {
	switch currency {
	case "BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "UYI", "VND", "VUV", "XAF", "XOF", "XPF":
		return 0
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		return 3
	}
	return 2
}
