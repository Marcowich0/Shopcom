//go:build live

package bambulab

import (
	"context"
	"net/url"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
)

// The product from the spec, first without a variant and then with one from the list.
func TestLive(t *testing.T) {
	c := New(fetch.New(fetch.Options{}))
	u, _ := url.Parse("https://eu.store.bambulab.com/products/pla-basic-filament")
	list, err := c.Read(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Variants) < 20 || list.Price != nil {
		t.Fatalf("%d variants, price %v", len(list.Variants), list.Price)
	}
	want := list.Variants[len(list.Variants)-1]
	u, _ = url.Parse(want.URL)
	p, err := c.Read(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	if p.Variant != want.Name || p.Price == nil || want.Price == nil || *p.Price != *want.Price || p.Price.Currency != "EUR" || p.URL != want.URL {
		t.Errorf("got %+v, want %+v", p, want)
	}
	t.Logf("%d variants; %s, %s: %d %s, %s, %s", len(list.Variants), p.Name, p.Variant, p.Price.Minor, p.Price.Currency, p.Stock, p.URL)
}
