package extract

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// read parses a page and fails on any error but ErrPartial.
func read(t *testing.T, link, body string) shop.Product {
	t.Helper()
	got, err := page(t, link, body).ShopProduct()
	if err != nil && !errors.Is(err, shop.ErrPartial) {
		t.Fatalf("%s: %v", link, err)
	}
	return got
}

func price(p shop.Product) string {
	if p.Price == nil {
		return "none"
	}
	return fmt.Sprintf("%d %s", p.Price.Minor, p.Price.Currency)
}

// A variant without codes of its own must not get those of the product, which are often
// those of the first variant.
func TestVariantCodes(t *testing.T) {
	const link = "https://shop.dk/products/card"
	body := ld(`{"@type":"Product","name":"High Endurance","gtin13":"0619659173104","mpn":"SDSQQNR-128G-GN6IA","offers":[
		{"sku":"A","name":"128 GB","url":"/products/card?variant=1","price":"300"},
		{"sku":"B","name":"64 GB","url":"/products/card?variant=2","price":"200"}]}`)
	if got := read(t, link+"?variant=2", body); got.Variant != "64 GB" || got.EAN != "" || got.MPN != "" {
		t.Errorf("chosen: %s", show(got))
	}
	if got := read(t, link, body); len(got.Variants) != 2 || got.EAN != "" || got.MPN != "" || got.Variants[1].EAN != "" {
		t.Errorf("list: %s", show(got))
	}

	// The same code on every variant is that of none of them.
	body = ld(`{"@type":"ProductGroup","name":"Headset","hasVariant":[
		{"@type":"Product","name":"Black","sku":"1","mpn":"WH-1","gtin":"4006381333931","offers":{"url":"/products/card?c=1","price":"1"}},
		{"@type":"Product","name":"Silver","sku":"2","mpn":"wh-1","offers":{"url":"/products/card?c=2","price":"1","gtin":"0619659173104"}}]}`)
	if got := read(t, link+"?c=2", body); got.Variant != "Silver" || got.MPN != "" || got.EAN != "0619659173104" {
		t.Errorf("shared part number: %s", show(got))
	}

	// With a single variant there is no doubt.
	body = ld(`{"@type":"ProductGroup","name":"Headset","gtin":"4006381333931","hasVariant":{"@type":"Product","name":"Black","offers":{"price":"1"}}}`)
	if got := read(t, link, body); got.EAN != "4006381333931" {
		t.Errorf("only variant: %s", show(got))
	}
}

func TestUsedCondition(t *testing.T) {
	const link = "https://shop.dk/disk"
	for _, c := range []struct{ body, name, price string }{
		{`"offers":{"price":"900","itemCondition":"https://schema.org/UsedCondition"}`, "Used: Disk", "90000 DKK"},
		{`"itemCondition":"RefurbishedCondition","offers":{"price":"900"}`, "Refurbished: Disk", "90000 DKK"},
		{`"offers":{"price":"900","itemCondition":"NewCondition"}`, "Disk", "90000 DKK"},
		{`"offers":[{"price":"900"},{"price":"500","itemCondition":"UsedCondition"}]`, "Disk", "90000 DKK"},
		// The price of a used one is not the price of a new one that has none.
		{`"offers":[{"availability":"OutOfStock"},{"price":"500","itemCondition":"UsedCondition"}]`, "Disk", "none"},
	} {
		if got := read(t, link, ld(`{"@type":"Product","name":"Disk",`+c.body+`}`)); got.Name != c.name || price(got) != c.price {
			t.Errorf("%s: got %q, %s", c.body, got.Name, price(got))
		}
	}
	got := read(t, link, ld(`{"@type":"Product","name":"Disk (brugt)","offers":{"price":"900","itemCondition":"UsedCondition"}}`))
	if got.Name != "Disk (brugt)" {
		t.Errorf("said twice: %q", got.Name)
	}

	body := ld(`{"@type":"Product","name":"Phone","offers":[
		{"sku":"A","name":"Black","price":"300","itemCondition":"UsedCondition"},
		{"sku":"B","name":"Blue","price":"200","itemCondition":"UsedCondition"}]}`)
	list := read(t, link, body)
	if len(list.Variants) != 2 || list.Variants[0].Name != "Used: Black" {
		t.Fatalf("variants: %s", show(list))
	}
	if got := read(t, list.Variants[0].URL, body); got.Variant != list.Variants[0].Name || got.Name != "Phone" {
		t.Errorf("chosen: %s", show(got))
	}
	if got := read(t, link, `<meta property="og:title" content="Disk"><meta property="product:price:amount" content="99"><meta property="product:condition" content="refurbished">`); got.Name != "Refurbished: Disk" {
		t.Errorf("meta tags: %q", got.Name)
	}
}

func TestThousands(t *testing.T) {
	const link = "https://shop.dk/x"
	micro := func(s string) string {
		return `<div itemscope itemtype="http://schema.org/Product"><h1 itemprop="name">T</h1><div itemprop="offers" itemscope itemtype="http://schema.org/Offer">` + s + `</div></div>`
	}
	for body, want := range map[string]string{
		micro(`<span itemprop="price">2.843</span>`):                                              "284300 DKK",
		micro(`<span itemprop="price">2.843,00 kr.</span>`):                                       "284300 DKK",
		micro(`<span itemprop="price">351.00</span>`):                                             "35100 DKK",
		micro(`<span itemprop="price">351<sup>95</sup></span>`):                                   "35195 DKK",
		micro(`<span itemprop="price">1.351,<sup>95</sup> kr.</span>`):                            "135195 DKK",
		micro(`<span itemprop="price" content="2843">2.843</span>`):                               "284300 DKK",
		micro(`<meta itemprop="price" content="2.843">`):                                          "none",
		ld(`{"@type":"Product","name":"T","offers":{"price":"2.843"}}`):                           "none",
		ld(`{"@type":"Product","name":"T","offers":{"price":2.843}}`):                             "284 DKK",
		ld(`{"@type":"Product","name":"T","offers":{"price":"2843.000"}}`):                        "284300 DKK",
		ld(`{"@type":"Product","name":"T","offers":{"price":"0.995"}}`):                           "100 DKK",
		ld(`{"@type":"Product","name":"T","offers":{"price":"2.843,00"}}`):                        "284300 DKK",
		`<meta property="og:title" content="T"><meta property="og:price:amount" content="2.843">`: "none",
	} {
		if got := price(read(t, link, body)); got != want {
			t.Errorf("%s: got %s, want %s", body, got, want)
		}
	}
}

func TestVariantIsNotGuessed(t *testing.T) {
	const link = "https://shop.dk/products/tee"
	for name, body := range map[string]string{
		"offers that share a sku": ld(`{"@type":"Product","name":"Tee","offers":[
			{"sku":"TEE","name":"S","url":"/products/tee?variant=1","price":"100"},
			{"sku":"TEE","name":"L","url":"/products/tee?variant=2","price":"120"}]}`),
		"a product for each": ld(`[
			{"@type":"Product","name":"Tee","sku":"S","gtin13":"4006381333931","offers":{"url":"/products/tee?variant=1","price":"100"}},
			{"@type":"Product","name":"Tee","sku":"L","gtin13":"0619659173104","offers":{"url":"/products/tee?variant=2","price":"120"}}]`),
		"a product for each, with names": ld(`[
			{"@type":"Product","name":"Tee - Small","url":"/products/tee?variant=1","offers":{"price":"100"}},
			{"@type":"Product","name":"Tee - Large","url":"/products/tee?variant=2","offers":{"price":"120"}}]`),
		"one is the page itself": ld(`{"@type":"ProductGroup","name":"Tee","hasVariant":[
			{"@type":"Product","name":"S","offers":{"url":"/products/tee","price":"100"}},
			{"@type":"Product","name":"L","offers":{"url":"/products/tee?variant=2","price":"120"}}]}`),
	} {
		if got := read(t, link+"?variant=2", body); price(got) != "12000 DKK" || got.URL != link+"?variant=2" || got.EAN == "4006381333931" {
			t.Errorf("%s: got %s", name, show(got))
		}
		if name == "one is the page itself" {
			continue
		}
		if got := read(t, link, body); got.Price != nil || len(got.Variants) != 2 || got.Name != "Tee" {
			t.Errorf("%s, not chosen: got %s", name, show(got))
		}
	}

	body := ld(`{"@type":"Product","name":"SSD","offers":[{"name":"1 TB","price":"500"},{"name":"2 TB","price":"900"}]}`)
	list := read(t, link, body)
	if len(list.Variants) != 2 {
		t.Fatalf("only names: got %s", show(list))
	}
	if got := read(t, list.Variants[1].URL, body); price(got) != "90000 DKK" || got.Variant != "2 TB" {
		t.Errorf("only names, chosen: got %s", show(got))
	}
}

// Two descriptions of one thing, as from a theme and a plugin, are not a choice.
func TestRepeatedProduct(t *testing.T) {
	got := read(t, "https://shop.dk/tee", ld(`{"@type":"Product","name":"Tee","sku":"17","url":"/tee","offers":{"price":"100"}}`)+
		ld(`{"@type":"Product","name":"Tee","sku":"TEE-1","gtin":"4006381333931","url":"https://www.shop.dk/tee/","offers":{"price":"100.00"}}`))
	if price(got) != "10000 DKK" || len(got.Variants) != 0 {
		t.Errorf("got %s", show(got))
	}
	// Different things that all claim to be the page are no product.
	_, err := page(t, "https://shop.dk/c", ld(`[{"@type":"Product","name":"Lamp","url":"/c","offers":{"price":"1"}},{"@type":"Product","name":"Chair","url":"/c","offers":{"price":"2"}}]`)).ShopProduct()
	if !errors.Is(err, shop.ErrNotProduct) {
		t.Errorf("a list: %v", err)
	}
}

func TestLinkKeepsTheVariant(t *testing.T) {
	const link = "https://shop.dk/products/tee"
	canonical := `<link rel="canonical" href="` + link + `">`
	body := canonical + ld(`{"@type":"Product","name":"Tee","offers":{"url":"/products/tee?variant=2","price":"120"}}`)
	for asked, want := range map[string]string{
		link + "?variant=2&utm_source=x": link + "?variant=2",
		link + "?utm_source=x":           link,
		link + "#reviews":                link,
	} {
		if got := read(t, asked, body); got.URL != want {
			t.Errorf("%s became %s", asked, got.URL)
		}
	}
}

func TestRelatedProductIsNotTheMainOne(t *testing.T) {
	const link = "https://shop.dk/p/1"
	related := ld(`{"@type":"Product","name":"Thing","url":"/thing","offers":{"price":"100"}}`)
	got := read(t, link, `<title>Thing Pro - Shop</title><h1>Thing Pro</h1>`+related+ld(`{"@type":"Product","name":"Thing Pro 128 GB","offers":{"price":"900"}}`))
	if got.Name != "Thing Pro 128 GB" {
		t.Errorf("got %q", got.Name)
	}
	got = read(t, link, `<title>Thing Pro - Shop</title>`+related+ld(`{"@type":"Product","name":"Thing Pro","url":"/pro","offers":{"price":"900"}}`))
	if got.Name != "Thing Pro" {
		t.Errorf("both start the title: got %q", got.Name)
	}
	other := ld(`{"@type":"Product","name":"Other","url":"/other","offers":{"price":"10"}}`)
	got = read(t, link, other+`<div itemscope itemtype="http://schema.org/Product"><h1 itemprop="name">Main</h1>
		<div itemprop="offers" itemscope itemtype="http://schema.org/Offer"><meta itemprop="price" content="900"></div></div>`)
	if got.Name != "Main" || price(got) != "90000 DKK" {
		t.Errorf("main one in microdata: got %s", show(got))
	}
	got = read(t, link, other+`<title>Main thing</title><meta property="og:title" content="Main thing"><meta property="product:price:amount" content="900">`)
	if got.Name != "Main thing" || price(got) != "90000 DKK" {
		t.Errorf("main one in meta tags: got %s", show(got))
	}
	// A page for a brand, where the names start with its title.
	if _, ok := page(t, link, `<h1>Acme</h1>`+ld(`[{"@type":"Product","name":"Acme lamp","url":"/a"},{"@type":"Product","name":"Acme chair","url":"/b"}]`)).Product(); ok {
		t.Error("a brand page became a product")
	}
}

func TestStockTexts(t *testing.T) {
	for text, want := range map[string]shop.Stock{
		"Ikke længere på lager":                  shop.StockOut,
		"Ikke på eget lager":                     shop.StockOut,
		"Ej på lager":                            shop.StockOut,
		"Forventes på lager 15. januar":          shop.StockOut,
		"Kommer på lager":                        shop.StockOut,
		"Kommer snart på lager":                  shop.StockOut,
		"Snart på lager igen":                    shop.StockOut,
		"På lager igen om 5 dage":                shop.StockOut,
		"På lager fra d. 12/1":                   shop.StockOut,
		"Få besked, når varen er på lager":       shop.StockOut,
		"Antal på lager: 0":                      shop.StockOut,
		"0 in stock":                             shop.StockOut,
		"no longer in stock":                     shop.StockOut,
		"Not currently in stock":                 shop.StockOut,
		"Back in stock soon":                     shop.StockOut,
		"In stock from 5 January":                shop.StockOut,
		"Antal på lager: 10":                     shop.StockIn,
		"100 på lager":                           shop.StockIn,
		"På lager - forventet levering 1-2 dage": shop.StockIn,
		"På lager. Levering om 2 dage":           shop.StockIn,
		"På lager igen!":                         shop.StockIn,
		"In stock, ships in 2 days":              shop.StockIn,
		"In stock at our warehouse":              shop.StockIn,
	} {
		if got := ParseStock(text); got != want {
			t.Errorf("ParseStock(%q) = %s, want %s", text, got, want)
		}
	}
}

func TestAggregateCurrency(t *testing.T) {
	for offers, want := range map[string]string{
		`{"@type":"AggregateOffer","priceCurrency":"EUR","offers":[{"@type":"Offer","price":"99"}]}`:                       "9900 EUR",
		`{"@type":"AggregateOffer","priceCurrency":"EUR","offers":[{"@type":"Offer","price":"99","priceCurrency":"SEK"}]}`: "9900 SEK",
		`{"@type":"AggregateOffer","offers":[{"@type":"Offer","price":"99"}]}`:                                             "9900 DKK",
	} {
		if got := price(read(t, "https://shop.dk/x", ld(`{"@type":"Product","name":"T","offers":`+offers+`}`))); got != want {
			t.Errorf("%s: got %s, want %s", offers, got, want)
		}
	}
}

// Small pages that used to cost seconds or gigabytes.
func TestHostilePages(t *testing.T) {
	refs := func(id string, n int) string {
		return "[" + strings.TrimSuffix(strings.Repeat(`{"@id":"`+id+`"},`, n), ",") + "]"
	}
	for name, body := range map[string]string{
		"commas": ld("[" + strings.Repeat(",", 2_000_000)),
		"references": ld(`[{"@type":"ProductGroup","name":"g","hasVariant":` + refs("a", 5000) + `},{"@id":"a","name":"v","offers":` + refs("o", 5000) +
			`},{"@id":"o","price":1,"shippingDetails":` + refs("s", 5000) + `},{"@id":"s","shippingRate":{"value":1}}]`),
		"nested text": `<div itemscope itemtype="Product">` + strings.Repeat(`<b itemprop="name">`, 400) + strings.Repeat("a ", 1_000_000) + `</div>`,
		"products":    ld(`[`+strings.TrimSuffix(strings.Repeat(`{"@type":"Product","name":"x","url":"/x?a","sku":"1","offers":{"price":1}},`, 20_000), ",")+`]`) + strings.Repeat("<h1>x</h1>", 20_000),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		_, _ = page(t, "https://shop.dk/x", body).ShopProduct()
		runtime.ReadMemStats(&after)
		took, used := time.Since(start), (after.TotalAlloc-before.TotalAlloc)>>20
		t.Logf("%s: %d KB of page, %v, %d MB", name, len(body)>>10, took.Round(time.Millisecond), used)
		if took > 10*time.Second || used > 1000 {
			t.Errorf("%s: a page of %d KB cost %v and %d MB", name, len(body)>>10, took, used)
		}
	}
}
