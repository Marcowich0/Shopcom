//go:build live

package farnell

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// The power supply from the spec. The API is only used if FARNELL_API_KEY is set.
func TestLive(t *testing.T) {
	c := New(fetch.New(fetch.Options{}), func() string { return os.Getenv("FARNELL_API_KEY") })
	u, _ := url.Parse(powerSupply)
	p, err := c.Read(context.Background(), u)
	if p.MPN != "UHP-350-24" || !strings.EqualFold(p.Brand, "Mean Well") {
		t.Errorf("got %+v", p)
	}
	if os.Getenv("FARNELL_API_KEY") == "" {
		if !errors.Is(err, shop.ErrNeedsKey) || !errors.Is(err, shop.ErrPartial) {
			t.Errorf("error %v", err)
		}
		t.Skip("no key, so only the link was read")
	}
	if err != nil || p.Price == nil {
		t.Fatalf("got %+v, %v", p, err)
	}
	found, err := c.Search(context.Background(), shop.Query{MPN: p.MPN})
	if err != nil || len(found) == 0 {
		t.Errorf("search: %+v, %v", found, err)
	}
	t.Logf("%+v, price %+v", p, p.Price)
}
