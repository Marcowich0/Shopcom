// Package power reads product pages from power.dk and searches the shop.
//
// Everything on a product page is in its JSON-LD. robots.txt closes the shop's own
// search, so the search here uses the public list of product pages, the sitemap that
// robots.txt points to. It is downloaded once a week, 7 files and 8 MB, and kept in the
// data folder. The links in it hold the product's name, but not always the part number
// and never the barcode, so the likely ones are confirmed on their pages.
//
// # Shipping
//
// The page states one fee, 49 kr. on every product seen, without saying for which kind
// of delivery, so Product.ShippingUncertain is set. No page with the shop's general rule
// was found that programs may read, so there is no DefaultShipping.
package power

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Marcowich0/Shopcom/internal/extract"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/lookup"
)

// ID is the shop's ID.
const ID = "power"

const (
	host = "www.power.dk"
	site = "https://" + host

	// maxAge is when the product list is downloaded again. Searches wait for the new
	// one, since products are missing in the old one. It is only used if the new one
	// cannot be had.
	maxAge = 7 * 24 * time.Hour
	// retryAfter is the pause after a download that failed.
	retryAfter = 30 * time.Minute
	// downloadTimeout is for the whole list.
	downloadTimeout = 10 * time.Minute
)

// ErrNotReady means that there is no list, or only an old one. It is being downloaded, so
// the same search works a little later.
var ErrNotReady = errors.New("the list of products at Power is being downloaded, try again in a few minutes")

// Connector reads and searches Power.
type Connector struct {
	client  *fetch.Client
	dataDir string

	mu     sync.Mutex
	index  *index
	loaded bool // the saved list has been looked for
	// updating is closed when the running download ends, and nil if there is none.
	updating chan struct{}
	failure  error
	retryAt  time.Time
}

// New returns a Connector that fetches with client and keeps its product list in
// dataDir. It does no work: the first search, or Prepare, starts the download.
func New(client *fetch.Client, dataDir string) *Connector {
	return &Connector{client: client, dataDir: dataDir}
}

func (*Connector) ID() string        { return ID }
func (*Connector) Name() string      { return "Power" }
func (*Connector) Group() shop.Group { return shop.GroupCompare }

var productPath = regexp.MustCompile(`^(?:/[^/]+)+/p-(\d+)/?$`)

func productID(u *url.URL) string {
	if h := strings.ToLower(u.Hostname()); h != host && h != "power.dk" {
		return ""
	}
	if m := productPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

// Handles accepts links to a product. "/p-<id>/" alone does not work at the shop.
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
	if link, e := url.Parse(p.URL); e != nil || productID(link) != id {
		p.URL = site + res.URL.EscapedPath()
	}
	return p, err
}

// Search looks for q in the product list and confirms the likely ones on their pages.
// It returns ErrNotReady while the list is being downloaded.
func (c *Connector) Search(ctx context.Context, q shop.Query) ([]shop.Product, error) {
	x, err := c.current()
	if err != nil {
		return nil, err
	}
	if q.Name == "" && !match.SameMPN(q.MPN, q.MPN) {
		return nil, nil // the list has no barcodes
	}
	return lookup.Find(ctx, q, []lookup.Query{{Kind: lookup.ByName}}, lookup.Shop{
		Checked: true,
		List:    func(context.Context, string) ([]lookup.Candidate, error) { return x.search(q), nil },
		Read: func(ctx context.Context, r lookup.Candidate) (shop.Product, error) {
			u, err := url.Parse(r.URL)
			if err != nil {
				return shop.Product{}, shop.ErrNotProduct
			}
			return c.Read(ctx, u)
		},
	})
}

// Prepare starts the download of the product list if it is missing or old, and returns
// at once. Calling it when the app starts means that the first search does not fail.
func (c *Connector) Prepare() { _, _ = c.current() }

// current returns the list to search in, and starts a download if it is time.
func (c *Connector) current() (*index, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		c.loaded = true
		x, err := load(c.dataDir)
		if err == nil {
			c.index = x
		} else if !errors.Is(err, os.ErrNotExist) {
			c.failure = err // and a new one replaces it
		}
	}
	now := time.Now()
	if c.updating == nil && now.After(c.retryAt) && (c.index == nil || now.Sub(c.index.made) > maxAge) {
		done := make(chan struct{})
		c.updating = done
		go func() {
			defer close(done)
			ctx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
			defer cancel()
			c.update(ctx)
		}()
	}
	switch {
	case c.index != nil && (c.updating == nil || now.Sub(c.index.made) <= maxAge):
		return c.index, nil
	case c.updating == nil && errors.Is(c.failure, shop.ErrNotFound):
		// The missing page is the list, not the product.
		return nil, fmt.Errorf("%w: the last attempt failed: %v", ErrNotReady, c.failure)
	case c.updating == nil && c.failure != nil:
		return nil, fmt.Errorf("%w: the last attempt failed: %w", ErrNotReady, c.failure)
	}
	return nil, ErrNotReady
}

// update replaces the list. On failure the old one stays in use.
func (c *Connector) update(ctx context.Context) {
	x, err := download(ctx, c.client)
	if err != nil {
		slog.Warn("the product list of Power could not be downloaded", "error", err)
	} else if err := x.save(c.dataDir); err != nil {
		// It still works until the app restarts.
		slog.Warn("the product list of Power could not be saved", "error", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updating, c.failure = nil, err
	if err != nil {
		c.retryAt = time.Now().Add(retryAfter)
		var pause *fetch.BackoffError
		if errors.As(err, &pause) && pause.Until.After(c.retryAt) {
			c.retryAt = pause.Until
		}
		return
	}
	c.index = x
}
