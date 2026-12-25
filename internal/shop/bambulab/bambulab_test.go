package bambulab

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const plaBasic = `<!doctype html><title>PLA Basic | Bambu Lab EU Store</title>
<link rel="canonical" href="https://eu.store.bambulab.com/products/pla-basic-filament" />
<script type="application/ld+json">{
  "@context": "https://schema.org/", "@type": "ProductGroup", "name": "PLA Basic",
  "url": "https://eu.store.bambulab.com/products/pla-basic-filament",
  "brand": {"@type": "Brand", "name": "Bambu Lab"}, "productGroupID": "7711728074971",
  "hasVariant": [
    {"@type": "Product", "sku": "42911327846619", "image": "https://store.bblcdn.eu/white.jpg",
     "name": "PLA Basic - Jade White (10100) / Refill / 1kg",
     "offers": {"@type": "Offer", "url": "https://eu.store.bambulab.com/products/pla-basic-filament?id=42911327846619",
      "priceCurrency": "EUR", "price": 16.99, "itemCondition": "https://schema.org/NewCondition", "availability": "https://schema.org/InStock"}},
    {"@type": "Product", "sku": "43992829919451", "image": "https://store.bblcdn.eu/spool.jpg",
     "name": "PLA Basic - Jade White (10100) / Filament with spool / 1kg",
     "offers": {"@type": "Offer", "url": "https://eu.store.bambulab.com/products/pla-basic-filament?id=43992829919451",
      "priceCurrency": "EUR", "price": 19.99, "itemCondition": "https://schema.org/NewCondition", "availability": "https://schema.org/OutOfStock"}}
  ]}</script>
<body><ul><li>Free Shipping over €55 (most EU countries)</li><li>Free shipping excluding printers, AMS and Smoke Purifier.</li></ul>
<script>(self.__next_f=self.__next_f||[]).push([0])</script>
<script>self.__next_f.push([1,"0:{\"P\":null}\n118:T8,1:\u003cb\u003e\nx\n121:{\"gradientDiscountPrice\":12.7425,\"thresholdValue\":4}\n122:{\"gradientDiscountPrice\":11.0435,\"threshold"])</script>
<script>self.__next_f.push([1,"Value\":6}\n120:[\"$121\",\"$122\"]\n119:{\"id\":\"42911327846619\",\"price\":16.99,\"gradientDiscountSkus\":\"$120\"}\n"])</script>
<script>self.__next_f.push([1,"17f:[\"$\",\"div\",null,{\"skus\":[{\"id\":\"43992829919451\",\"price\":19.99,\"gradientDiscountSkus\":[{\"gradientDiscountPrice\":14.9925,\"thresholdValue\":4},{\"gradientDiscountPrice\":19.99,\"thresholdValue\":5},{\"gradientDiscountPrice\":10.5947,\"thresholdValue\":14}]}]}]\n"])</script></body>`

// printer is not in the shipping rule, so its page does not name the limit.
const printer = `<!doctype html><title>Bambu Lab A1 mini 3D Printer</title>
<script type="application/ld+json">{
  "@type": "ProductGroup", "name": "Bambu Lab A1 mini 3D Printer", "url": "https://eu.store.bambulab.com/products/a1-mini",
  "hasVariant": [{"@type": "Product", "sku": "599117891173982224", "name": "Bambu Lab A1 mini 3D Printer - A1 mini",
     "offers": {"@type": "Offer", "url": "https://eu.store.bambulab.com/products/a1-mini?id=599117891173982224",
      "priceCurrency": "EUR", "price": 179, "availability": "https://schema.org/InStock"}}]}</script>
<body><p>€55.00 off a hotend</p><p>Shipping rates vary by locations.</p>
<script>self.__next_f.push([1,"1:{\"tip\":\"Enjoy free shipping on orders over €55 (most EU countries), excluding printers\",\"id\":\"599117891173982224\",\"gradientDiscountSkus\":null}\n"])</script></body>`

const oil = `<!doctype html><title>Lubricant Oil</title>
<script type="application/ld+json">{
  "@type": "ProductGroup", "name": "Lubricant Oil", "brand": {"@type": "Brand", "name": "Bambu Lab"},
  "url": "https://eu.store.bambulab.com/products/lubricant-oil",
  "hasVariant": [{"@type": "Product", "sku": "53559258480988", "name": "Lubricant Oil - All Series",
     "offers": {"@type": "Offer", "url": "https://eu.store.bambulab.com/products/lubricant-oil?id=53559258480988",
      "priceCurrency": "EUR", "price": 6.99, "availability": "https://schema.org/InStock"}}]}</script>`

func euros(cents int64) shop.Money { return shop.Money{Minor: cents, Currency: "EUR"} }

func read(t *testing.T, link string) (shop.Product, error) {
	t.Helper()
	c := New(fetchtest.New(t, fetchtest.Shops{
		"eu.store.bambulab.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/products/pla-basic-filament":
				fetchtest.Page(plaBasic).ServeHTTP(w, r)
			case "/products/lubricant-oil":
				fetchtest.Page(oil).ServeHTTP(w, r)
			case "/products/a1-mini":
				fetchtest.Page(printer).ServeHTTP(w, r)
			case "/products/empty":
				fetchtest.Page(`<title>Bambu Lab EU Store</title><meta property="og:title" content="Shop">`).ServeHTTP(w, r)
			default:
				http.NotFound(w, r)
			}
		}),
	}))
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Handles(u) {
		t.Fatalf("Handles(%s) = false", link)
	}
	return c.Read(context.Background(), u)
}

func TestListOfVariants(t *testing.T) {
	for _, query := range []string{"", "?utm_source=x", "?id=1"} {
		p, err := read(t, "https://eu.store.bambulab.com/products/pla-basic-filament"+query)
		if err != nil {
			t.Fatal(err)
		}
		if p.ShopID != ID || p.Name != "PLA Basic" || p.Brand != "Bambu Lab" || p.Price != nil || p.FetchedAt.IsZero() ||
			p.URL != "https://eu.store.bambulab.com/products/pla-basic-filament" {
			t.Errorf("%s: got %+v", query, p)
		}
		if len(p.Variants) != 2 {
			t.Fatalf("%s: %d variants", query, len(p.Variants))
		}
		v := p.Variants[1]
		if v.ID != "43992829919451" || v.Name != "Jade White (10100) / Filament with spool / 1kg" || v.Price == nil ||
			*v.Price != (shop.Money{Minor: 2100, Currency: "EUR"}) || v.Stock != shop.StockOut {
			t.Errorf("got %+v, price %v", v, v.Price)
		}
		if v.Listed == nil || *v.Listed != euros(1999) || !p.VATConverted {
			t.Errorf("listed %v, converted %v", v.Listed, p.VATConverted)
		}
		// The step from 5 is no cheaper than one roll.
		if want := []shop.QuantityPrice{{From: 4, Price: euros(1575)}, {From: 14, Price: euros(1112)}}; !slices.Equal(v.QuantityPrices, want) {
			t.Errorf("quantity prices %+v", v.QuantityPrices)
		}
	}
}

// The link in the list must give the same variant when it is read again, and so must
// the other forms a link can have.
func TestChosenVariant(t *testing.T) {
	const want = "https://eu.store.bambulab.com/products/pla-basic-filament?id=42911327846619"
	for _, link := range []string{
		want,
		"https://eu.store.bambulab.com/en/products/pla-basic-filament?id=42911327846619&utm_source=x",
		"https://eu.store.bambulab.com/de/products/pla-basic-filament?variant=42911327846619",
		"https://eu.store.bambulab.com/collections/pla/products/pla-basic-filament/?id=42911327846619#reviews",
		"https://us.store.bambulab.com/products/pla-basic-filament?id=42911327846619",
	} {
		p, err := read(t, link)
		if err != nil {
			t.Fatalf("%s: %v", link, err)
		}
		if p.URL != want || p.Variant != "Jade White (10100) / Refill / 1kg" || p.Price == nil ||
			*p.Price != (shop.Money{Minor: 1785, Currency: "EUR"}) || !p.VATIncluded || p.Stock != shop.StockIn ||
			p.Image != "https://store.bblcdn.eu/white.jpg" || len(p.Variants) != 0 {
			t.Errorf("%s: got %+v, price %v", link, p, p.Price)
		}
	}
}

func TestQuantityPrices(t *testing.T) {
	p, err := read(t, "https://eu.store.bambulab.com/products/pla-basic-filament?id=42911327846619")
	if err != nil || p.Listed == nil || *p.Listed != euros(1699) || !p.VATConverted {
		t.Errorf("got %+v, %v", p, err)
	}
	if want := []shop.QuantityPrice{{From: 4, Price: euros(1338)}, {From: 6, Price: euros(1160)}}; !slices.Equal(p.QuantityPrices, want) {
		t.Errorf("got %+v", p.QuantityPrices)
	}
}

func TestShippingRule(t *testing.T) {
	for link, excluded := range map[string]bool{
		"https://eu.store.bambulab.com/products/pla-basic-filament": false,
		"https://eu.store.bambulab.com/products/a1-mini":            true,
	} {
		if p, err := read(t, link); err != nil || p.NoShippingRule != excluded || p.Shipping != nil {
			t.Errorf("%s: got %+v, %v", link, p, err)
		}
	}
}

func TestOnlyVariant(t *testing.T) {
	p, err := read(t, "https://eu.store.bambulab.com/products/lubricant-oil")
	if err != nil || p.Price == nil || p.Price.Minor != 734 || p.Variant != "All Series" || len(p.Variants) != 0 {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestNoProduct(t *testing.T) {
	if _, err := read(t, "https://eu.store.bambulab.com/products/gone"); !errors.Is(err, shop.ErrNotFound) {
		t.Errorf("a missing page: %v", err)
	}
	if _, err := read(t, "https://eu.store.bambulab.com/products/empty"); !errors.Is(err, shop.ErrNotProduct) {
		t.Errorf("a page without a product: %v", err)
	}
}

func TestHandles(t *testing.T) {
	for link, want := range map[string]bool{
		"https://store.bambulab.com/products/a1-mini":                  true,
		"https://eu.store.bambulab.com/collections/filament":           false,
		"https://eu.store.bambulab.com/":                               false,
		"https://bambulab.com/en/a1-mini":                              false,
		"https://eu.store.bambulab.com.evil.example/products/a1-mini":  false,
		"https://notstore.bambulab.com/products/pla":                   false,
		"https://eu.store.bambulab.com/products/pla-basic-filament/no": false,
	} {
		u, _ := url.Parse(link)
		if got := New(nil).Handles(u); got != want {
			t.Errorf("Handles(%s) = %v", link, got)
		}
	}
}

func TestInDenmark(t *testing.T) {
	for listed, want := range map[int64]int64{1190: 1250, 1699: 1785, 1999: 2100, 17900: 18803} {
		if got := inDenmark(&shop.Money{Minor: listed, Currency: "EUR"}); got.Minor != want || got.Currency != "EUR" {
			t.Errorf("inDenmark(%d) = %+v, want %d", listed, got, want)
		}
	}
	if inDenmark(nil) != nil {
		t.Error("a price came from nothing")
	}
}
