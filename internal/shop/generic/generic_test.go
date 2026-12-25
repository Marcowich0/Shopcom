package generic

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const (
	// Cut down from let-elektronik.dk.
	jsonLD = `<!doctype html><title>Arduino Starter Kit</title><meta property="og:type" content="product" />
<meta property="product:shipping_cost:amount" content="52" /><meta property="product:shipping_cost:currency" content="DKK" />
<script type="application/ld+json">{"@context": "http://schema.org/","@type": "Product","name": "Arduino Starter Kit, 264 dele",
"url": "https:\/\/shop.dk\/arduino-starter-kit","image": "https://shop.dk/kit.jpg","sku": "600001","brand": {"@type": "Brand","name": "Let-Elektronik"},
"offers": {"@type": "Offer","url": "https:\/\/shop.dk\/arduino-starter-kit","priceCurrency": "DKK","price": "645.00","availability": "https:\/\/schema.org\/InStock"}}</script>`

	microdata = `<!doctype html><title>Kabel</title><div itemscope itemtype="https://schema.org/Product">
<h1 itemprop="name">USB-kabel 2 m</h1><meta itemprop="gtin13" content="4006381333931">
<div itemprop="offers" itemscope itemtype="https://schema.org/Offer"><meta itemprop="price" content="49.95"><meta itemprop="priceCurrency" content="DKK">
<link itemprop="availability" href="https://schema.org/InStock"></div></div>`

	metaTags = `<!doctype html><title>Lampe</title><meta property="og:type" content="og:product"><meta property="og:title" content="Lampe">
<meta property="og:image" content="/lampe.jpg"><meta property="product:price:amount" content="199,00"><meta property="product:price:currency" content="DKK">`

	noPrice = `<!doctype html><title>Stol</title><meta property="og:type" content="product"><meta property="og:title" content="Stol">`

	exVAT = `<!doctype html><script type="application/ld+json">{"@type":"Product","name":"Relæ","offers":{"@type":"Offer","priceSpecification":
{"@type":"UnitPriceSpecification","price":"80.00","priceCurrency":"DKK","valueAddedTaxIncluded":false}}}</script>`

	// Cut down from cykelpartner.dk.
	variants = `<!doctype html><title>Cykelhjelm</title><link rel="canonical" href="https://shop.dk/helmet">
<script type="application/ld+json">{"@type":"Product","name":"Cykelhjelm","offers":[
{"@type":"Offer","name":"Cykelhjelm - Pink","sku":"SEVEN-9077","priceCurrency":"DKK","price":"179.00","availability":"http://schema.org/InStock"},
{"@type":"Offer","name":"Cykelhjelm - Blå","sku":"SEVEN-9076","priceCurrency":"DKK","price":"159.00","availability":"http://schema.org/InStock"}]}</script>`

	// Cut down from harald-nyborg.dk.
	category = `<!doctype html><title>Startkabler</title><meta property="og:type" content="website"/><meta property="og:title" content="Startkabler">
<script type="application/ld+json">{"@type":"ItemList","itemListElement":[
{"@type":"ListItem","item":{"@type":"Product","name":"Kabel A","offers":{"@type":"Offer","price":"889.00","url":"https://shop.dk/a"}}},
{"@type":"ListItem","item":{"@type":"Product","name":"Kabel B","offers":{"@type":"Offer","price":"499.00","url":"https://shop.dk/b"}}}]}</script>`

	article = `<!doctype html><title>Guide</title><meta property="og:type" content="article"><meta property="og:title" content="Guide"><meta property="og:image" content="/a.jpg">`
)

func reader(t *testing.T) *Connector {
	pages := map[string]string{
		"/kit": jsonLD, "/cable": microdata, "/lamp": metaTags, "/chair": noPrice, "/relay": exVAT, "/helmet": variants,
		"/cables": category, "/guide": article,
	}
	shopDK := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := pages[r.URL.Path]; ok {
			fetchtest.Page(body).ServeHTTP(w, r)
			return
		}
		switch r.URL.Path {
		case "/manual.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF"))
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
		case "/busy":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			http.NotFound(w, r)
		}
	})
	return New(fetchtest.New(t, fetchtest.Shops{
		"shop.dk": shopDK, "www.shop.dk": shopDK,
		"short.example": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://www.shop.dk"+r.URL.Path+"?utm_source=short", http.StatusFound)
		}),
	}))
}

func read(t *testing.T, link string) (shop.Product, error) {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	c := reader(t)
	if !c.Handles(u) {
		t.Fatalf("Handles(%s) = false", link)
	}
	return c.Read(context.Background(), u)
}

func TestRead(t *testing.T) {
	for _, c := range []struct {
		link, url, name string
		price           int64
		vat             bool
		err             error
	}{
		{"https://www.shop.dk/kit?utm_source=x", "https://www.shop.dk/kit", "Arduino Starter Kit, 264 dele", 64500, true, nil},
		{"https://shop.dk/cable", "https://shop.dk/cable", "USB-kabel 2 m", 4995, true, nil},
		{"https://shop.dk/lamp", "https://shop.dk/lamp", "Lampe", 19900, true, nil},
		{"https://shop.dk/relay", "https://shop.dk/relay", "Relæ", 8000, false, nil},
		{"https://shop.dk/chair", "https://shop.dk/chair", "Stol", 0, true, shop.ErrPartial},
		{"https://short.example/cable", "https://www.shop.dk/cable", "USB-kabel 2 m", 4995, true, nil},
	} {
		p, err := read(t, c.link)
		if !errors.Is(err, c.err) {
			t.Errorf("%s: error %v, want %v", c.link, err, c.err)
		}
		if p.ShopID != "web:shop.dk" || p.URL != c.url || p.Name != c.name || p.VATIncluded != c.vat || p.FetchedAt.IsZero() {
			t.Errorf("%s: got %+v", c.link, p)
		}
		if got := p.Price; c.price == 0 && got != nil || c.price > 0 && (got == nil || *got != shop.Money{Minor: c.price, Currency: "DKK"}) {
			t.Errorf("%s: price %v, want %d", c.link, got, c.price)
		}
	}
	p, _ := read(t, "https://shop.dk/kit")
	if p.Shipping == nil || p.Shipping.Minor != 5200 || p.Brand != "Let-Elektronik" || p.Stock != shop.StockIn {
		t.Errorf("got %+v", p)
	}
}

func TestVariants(t *testing.T) {
	list, err := read(t, "https://shop.dk/helmet")
	if err != nil || list.Price != nil || len(list.Variants) != 2 {
		t.Fatalf("got %+v, %v", list, err)
	}
	for _, link := range []string{list.Variants[1].URL, "https://shop.dk/helmet?variant=SEVEN-9076", "https://short.example/helmet#variant=SEVEN-9076"} {
		p, err := read(t, link)
		if err != nil || p.Variant != "Blå" || p.Price == nil || p.Price.Minor != 15900 || p.URL != list.Variants[1].URL {
			t.Errorf("%s: got %+v, %v", link, p, err)
		}
	}
}

func TestReadFails(t *testing.T) {
	for path, want := range map[string]error{
		"/cables":     shop.ErrNotProduct,
		"/guide":      shop.ErrNotProduct,
		"/manual.pdf": shop.ErrNotProduct,
		"/blocked":    shop.ErrBlocked,
		"/gone":       shop.ErrNotFound,
	} {
		if p, err := read(t, "https://shop.dk"+path); !errors.Is(err, want) || p.Name != "" {
			t.Errorf("%s: got %+v, %v, want %v", path, p, err, want)
		}
	}
	var pause *fetch.BackoffError
	if _, err := read(t, "https://shop.dk/busy"); !errors.As(err, &pause) {
		t.Errorf("/busy: got %v", err)
	}
}

func TestShopID(t *testing.T) {
	u, _ := url.Parse("https://WWW.Shop.dk:443/x")
	id := ShopID(u)
	if name, ok := ShopName(id); id != "web:shop.dk" || name != "shop.dk" || !ok {
		t.Errorf("got %q, %q, %v", id, name, ok)
	}
	for _, other := range []string{"proshop", ID} {
		if _, ok := ShopName(other); ok {
			t.Errorf("%q is not the ID of a single shop", other)
		}
	}
	mail, _ := url.Parse("mailto:a@shop.dk")
	if New(nil).Handles(mail) {
		t.Error("handles mailto")
	}
}
