//go:build e2e

package fakeshops

import (
	"errors"
	"net/url"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

func TestCatalogWorks(t *testing.T) {
	in := Internet(func() string { return "" }, func() string { return "" })
	for _, p := range catalog {
		u, err := url.Parse(p.url)
		if err != nil {
			t.Fatal(err)
		}
		c := in.Shops.For(u)
		if c == nil || c.ID() != p.shop {
			t.Errorf("%s is not read by %s", p.url, p.shop)
			continue
		}
		got, err := c.Read(t.Context(), u)
		if err != nil && !errors.Is(err, shop.ErrPartial) || got.Name == "" {
			t.Errorf("%s: %+v, %v", p.url, got, err)
		}
		pictures := []string{p.image}
		for _, v := range p.variants {
			pictures = append(pictures, v.Image)
		}
		for _, link := range pictures {
			if link == "" {
				continue
			}
			if res, err := in.Get(t.Context(), link); err != nil || len(res.Body) < 1000 {
				t.Errorf("%s: %v", link, err)
			}
		}
	}
}

func TestSuggestionAndBlockedShop(t *testing.T) {
	in := Internet(func() string { return "" }, func() string { return "" })
	cable := catalog[11]
	found, err := in.Shops.ByID("power").(shop.Searcher).Search(t.Context(), shop.Query{Name: cable.name, Brand: cable.brand})
	if err != nil || len(found) != 1 {
		t.Errorf("the cable at Power: %+v, %v", found, err)
	}
	u, _ := url.Parse("https://www.elgiganten.dk/product/1")
	if _, err := in.Shops.For(u).Read(t.Context(), u); !errors.Is(err, shop.ErrBlocked) {
		t.Errorf("a shop that blocks: %v", err)
	}
}
