package extract

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

func page(t *testing.T, link, body string) *Page {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse([]byte(body), u)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ld(s string) string { return `<script type="application/ld+json">` + s + `</script>` }

func dkk(minor int64) *shop.Money { return &shop.Money{Minor: minor, Currency: "DKK"} }

// show makes products comparable and readable, following pointers.
func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func check(t *testing.T, p *Page, want shop.Product, wantErr error) {
	t.Helper()
	got, err := p.ShopProduct()
	if !errors.Is(err, wantErr) {
		t.Errorf("error %v, want %v", err, wantErr)
	}
	if show(got) != show(want) {
		t.Errorf("got  %s\nwant %s", show(got), show(want))
	}
}

func TestProshopPage(t *testing.T) {
	const link = "https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance-microSDSD-100MBs-128GB/2773177"
	p := page(t, link+"?utm_source=x", ld(`{ "@context": "http://schema.org/", "@type": "Product",
		"name": "SANDISK High Endurance microSD/SD - 100MB/s - 128GB",
		"image": "https:/Images/915x900/2773177_788107200397.jpg",
		"mpn": "SDSQQNR-128G-GN6IA", "sku": "2773177", "gtin13": "0619659173104",
		"brand": { "@type": "Brand", "name": "SANDISK" },
		"offers": { "@type": "Offer", "priceCurrency": "DKK", "price": "351.00",
			"itemCondition": "http://schema.org/NewCondition", "availability": "http://schema.org/InStock",
			"shippingDetails": { "@type": "OfferShippingDetails",
				"shippingRate": { "@type": "MonetaryAmount", "value": "39.00", "currency": "DKK" },
				"shippingDestination": { "@type": "DefinedRegion", "addressCountry": "DK" },
				"deliveryTime": { "@type": "ShippingDeliveryTime",
					"handlingTime": { "@type": "QuantitativeValue", "minValue": "0", "maxValue": "0", "unitCode": "DAY" },
					"transitTime": { "@type": "QuantitativeValue", "minValue": "2", "maxValue": "3", "unitCode": "DAY" } } } } }`)+
		`<ol><li itemscope itemprop="itemListElement" itemtype="http://schema.org/ListItem"><span itemprop="name">Forside</span></li></ol>`)
	check(t, p, shop.Product{
		URL: link, Name: "SANDISK High Endurance microSD/SD - 100MB/s - 128GB", Brand: "SANDISK",
		Image: "https://www.proshop.dk/Images/915x900/2773177_788107200397.jpg",
		Price: dkk(35100), VATIncluded: true, Stock: shop.StockIn, Delivery: "2-3 days",
		EAN: "0619659173104", MPN: "SDSQQNR-128G-GN6IA", Shipping: dkk(3900),
	}, nil)
}

func TestPowerPage(t *testing.T) {
	const link = "https://www.power.dk/hvidevarer/kogeplader/smeg-si964pm-induktionskogeplade/p-1025068/"
	p := page(t, link, ld(`{"@context":"https://schema.org","@graph":[
		{"url":"`+link+`","name":"Smeg SI964PM induktionskogeplade","mainEntity":{"@id":"`+link+`#product"},"@type":"WebPage"},
		{"name":"Smeg SI964PM induktionskogeplade","image":["https://media.example/1025068.jpg"],"sku":"1025068","mpn":"SI964PM","gtin13":"8017709275822",
		 "brand":{"name":"Smeg","@type":"Brand"},
		 "offers":[{"url":"`+link+`","priceCurrency":"DKK","price":9495.0,"availability":"https://schema.org/InStock",
			"shippingDetails":{"shippingRate":{"value":399.0,"currency":"DKK","@type":"MonetaryAmount"},"shippingDestination":{"addressCountry":"DK","@type":"DefinedRegion"},"@type":"OfferShippingDetails"},
			"@type":"Offer"}],"@type":"Product","@id":"`+link+`#product"}]}`))
	check(t, p, shop.Product{
		URL: link, Name: "Smeg SI964PM induktionskogeplade", Brand: "Smeg", Image: "https://media.example/1025068.jpg",
		Price: dkk(949500), VATIncluded: true, Stock: shop.StockIn, EAN: "8017709275822", MPN: "SI964PM", Shipping: dkk(39900),
	}, nil)
}

func TestComputersalgPage(t *testing.T) {
	const link = "https://www.csmegastore.dk/i/9150907/ironwolf-8tb"
	p := page(t, link, `<ul><li itemprop="itemListElement" itemscope itemtype="https://schema.org/ListItem"><span itemprop="name">Lagring</span></li></ul>
	<div itemscope itemtype="http://schema.org/Product">
		<meta itemprop="mpn" content="ST8000VN002" />
		<div itemprop="brand" itemtype="https://schema.org/Brand" itemscope><meta itemprop="name" content="Seagate" /></div>
		<h1 itemprop="name">IRONWOLF 8TB NAS 3.5IN
			5400RPM</h1>
		EAN: <span class="value" itemprop="gtin13">0763649079409</span>
		<img src="/img/83055f93.jpg?fs=43&amp;bgcolor=white" itemprop="image">
		<div itemprop="offers" itemscope="" itemtype="http://schema.org/Offer">
			<span itemprop="priceCurrency" content="DKK">DKK</span>
			<span itemprop="price" content="2843"> 2.843,00 </span>
			<meta itemprop="availability" content="https://schema.org/InStock" />
			<div itemprop="shippingDetails" itemtype="https://schema.org/OfferShippingDetails" itemscope>
				<div itemprop="shippingRate" itemtype="https://schema.org/MonetaryAmount" itemscope>
					<meta itemprop="value" content="0" /><meta itemprop="currency" content="DKK" />
				</div>
				<div itemprop="shippingDestination" itemtype="https://schema.org/DefinedRegion" itemscope><meta itemprop="addressCountry" content="DK" /></div>
			</div>
		</div>
	</div>`)
	check(t, p, shop.Product{
		URL: link, Name: "IRONWOLF 8TB NAS 3.5IN 5400RPM", Brand: "Seagate",
		Image: "https://www.csmegastore.dk/img/83055f93.jpg?fs=43&bgcolor=white",
		Price: dkk(284300), VATIncluded: true, Stock: shop.StockIn, EAN: "0763649079409", MPN: "ST8000VN002", Shipping: dkk(0),
	}, nil)
}

const bambu = `{"@context": "https://schema.org/", "@type": "ProductGroup", "name": "PLA Basic",
	"url": "https://eu.store.bambulab.com/products/pla-basic-filament",
	"brand": {"@type": "Brand", "name": "Bambu Lab"},
	"hasVariant": [
		{"@type": "Product", "sku": "42911327846619", "image": "https://cdn.example/white.jpg", "name": "PLA Basic - Jade White / Refill / 1kg",
		 "offers": {"@type": "Offer", "url": "https://eu.store.bambulab.com/products/pla-basic-filament?id=42911327846619", "priceCurrency": "EUR", "price": 16.99, "availability": "https://schema.org/InStock"}},
		{"@type": "Product", "sku": "42911327977691", "image": "https://cdn.example/beige.jpg", "name": "PLA Basic - Beige / Refill / 1kg",
		 "offers": {"@type": "Offer", "url": "https://eu.store.bambulab.com/products/pla-basic-filament?id=42911327977691", "priceCurrency": "EUR", "price": 19.99, "availability": "https://schema.org/OutOfStock"}}
	]}`

func TestVariants(t *testing.T) {
	const link = "https://eu.store.bambulab.com/products/pla-basic-filament"
	white := shop.Variant{ID: "42911327846619", Name: "Jade White / Refill / 1kg", URL: link + "?id=42911327846619", Image: "https://cdn.example/white.jpg", Price: &shop.Money{Minor: 1699, Currency: "EUR"}, Stock: shop.StockIn}
	beige := shop.Variant{ID: "42911327977691", Name: "Beige / Refill / 1kg", URL: link + "?id=42911327977691", Image: "https://cdn.example/beige.jpg", Price: &shop.Money{Minor: 1999, Currency: "EUR"}, Stock: shop.StockOut}

	check(t, page(t, link, ld(bambu)), shop.Product{
		URL: link, Name: "PLA Basic", Brand: "Bambu Lab", Image: "https://cdn.example/white.jpg",
		VATIncluded: true, Stock: shop.StockUnknown, Variants: []shop.Variant{white, beige},
	}, nil)

	// A link to one variant chooses it.
	check(t, page(t, link+"?utm_source=x&id=42911327977691", ld(bambu)), shop.Product{
		URL: beige.URL, Name: "PLA Basic", Brand: "Bambu Lab", Image: beige.Image, Variant: beige.Name,
		Price: beige.Price, VATIncluded: true, Stock: shop.StockOut,
	}, nil)
}

// Seen at cykelpartner.dk: the variants are offers with a SKU and no link.
func TestVariantsWithoutLinks(t *testing.T) {
	const link = "https://shop.dk/helmet"
	body := ld(`{"@type":"Product","name":"Helmet","offers":[
		{"@type":"Offer","sku":"S-1","name":"Helmet - Blue & white","price":"100","availability":"InStock"},
		{"@type":"Offer","sku":"S-2","name":"Helmet - Pink","price":"120","availability":"InStock"}]}`)
	list, err := page(t, link, body).ShopProduct()
	if err != nil || list.Price != nil || len(list.Variants) != 2 || list.Variants[0].Name != "Blue & white" {
		t.Fatalf("got %s, %v", show(list), err)
	}
	for i, price := range []int64{10000, 12000} {
		v := list.Variants[i]
		got, err := page(t, v.URL, body).ShopProduct()
		if err != nil || got.Price == nil || got.Price.Minor != price || got.Variant != v.Name || got.URL != v.URL {
			t.Errorf("%s: got %s, %v", v.URL, show(got), err)
		}
	}
	got, err := page(t, link+"?utm_source=x&variant=S-2", body).ShopProduct()
	if err != nil || got.Variant != "Pink" || got.URL != link+"#variant=S-2" {
		t.Errorf("the shop's own parameter: got %s, %v", show(got), err)
	}
	got, err = page(t, link+"#variant=S-3", body).ShopProduct()
	if err != nil || got.URL != link || len(got.Variants) != 2 || got.Variants[0].URL != link+"#variant=S-1" {
		t.Errorf("a variant that is gone: got %s, %v", show(got), err)
	}
}

// Seen at let-elektronik.dk.
func TestShippingFromMetaTags(t *testing.T) {
	const tags = `<meta property="product:shipping_cost:amount" content="52"><meta property="product:shipping_cost:currency" content="DKK">`
	offer := func(more string) string {
		return ld(`{"@type":"Product","name":"Kit","offers":{"@type":"Offer","price":"645.00","priceCurrency":"DKK"` + more + `}}`)
	}
	got, err := page(t, "https://shop.dk/kit", tags+offer("")).ShopProduct()
	if err != nil || got.Shipping == nil || *got.Shipping != *dkk(5200) {
		t.Errorf("got %s, %v", show(got), err)
	}
	got, _ = page(t, "https://shop.dk/kit", tags+offer(`,"shippingDetails":{"shippingRate":{"value":25,"currency":"DKK"}}`)).ShopProduct()
	if got.Shipping == nil || *got.Shipping != *dkk(2500) {
		t.Errorf("the structured data counts first: got %s", show(got))
	}
}

// Some shops give every variant the SKU, the link and the name of the product.
func TestVariantsThatLookAlike(t *testing.T) {
	const link = "https://shop.dk/tee"
	body := ld(`{"@type":"ProductGroup","name":"Tee","hasVariant":[
		{"@type":"Product","sku":"T","name":"Tee","gtin":"4006825201031","url":"/tee","offers":{"@type":"Offer","price":"100"}},
		{"@type":"Product","sku":"T","name":"Tee","gtin":"4006381333931","url":"/tee","offers":{"@type":"Offer","price":"120"}}]}`)
	list, err := page(t, link, body).ShopProduct()
	if err != nil || len(list.Variants) != 2 || list.Variants[1].ID != "4006381333931" || list.Variants[1].Name != "(4006381333931)" {
		t.Fatalf("got %s, %v", show(list), err)
	}
	got, err := page(t, list.Variants[1].URL, body).ShopProduct()
	if err != nil || got.Price == nil || got.Price.Minor != 12000 {
		t.Errorf("got %s, %v", show(got), err)
	}
}

func TestVariantName(t *testing.T) {
	for _, c := range [][3]string{
		{"PLA Basic", "PLA Basic - Jade White / Refill", "Jade White / Refill"},
		{"Perfume 150 ml, Refill", "Perfume 150 ml, Refill 150 ml", "150 ml"},
		{"PLA", "PLABasic", "PLABasic"},
		{"Tee", "tee", ""},
		{"Tee", "Default Title", ""},
		{"Tee shirt", "Large", "Large"},
	} {
		if got := variantName(c[0], c[1]); got != c[2] {
			t.Errorf("variantName(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestVariantsAsOffers(t *testing.T) {
	const link = "https://shop.dk/products/tee"
	body := ld(`{"@type":"Product","name":"Tee","offers":[
		{"@type":"Offer","sku":"T-S","name":"Small","url":"/products/tee?variant=1","price":"100.00","priceCurrency":"DKK","availability":"InStock"},
		{"@type":"Offer","sku":"T-L","name":"Large","url":"/products/tee?variant=2","price":"120.00","priceCurrency":"DKK","availability":"InStock"}]}`)
	got, err := page(t, link, body).ShopProduct()
	if err != nil || got.Price != nil || len(got.Variants) != 2 || got.Variants[1].Name != "Large" || got.Variants[1].Price.Minor != 12000 {
		t.Errorf("got %s, %v", show(got), err)
	}
	got, err = page(t, link+"?variant=2", body).ShopProduct()
	if err != nil || got.Price == nil || got.Price.Minor != 12000 || got.Variant != "Large" || got.URL != link+"?variant=2" {
		t.Errorf("got %s, %v", show(got), err)
	}
}

func TestSloppyJSON(t *testing.T) {
	want := `{"@type":"Product","name":"A b"}`
	for name, s := range map[string]string{
		"clean":            `{"@type":"Product","name":"A b"}`,
		"html comment":     "<!--\n{\"@type\":\"Product\",\"name\":\"A b\"}\n-->",
		"cdata":            "//<![CDATA[\n{\"@type\":\"Product\",\"name\":\"A b\"}\n//]]>",
		"newline in text":  "{\"@type\":\"Product\",\"name\":\"A\nb\"}",
		"crlf in text":     "{\"@type\":\"Product\",\"name\":\"A\r\nb\"}",
		"tab in text":      "{\"@type\":\"Product\",\"name\":\"A\tb\"}",
		"trailing commas":  `{"@type":"Product","name":"A b", }`,
		"trailing comma 2": `[{"@type":"Product","name":"A b"},]`,
		"bad escape":       `{"@type":"Product","name":"A\ b"}`,
		"js comment":       `{"@type":"Product",/* name */"name":"A b"}`,
		"inner comment":    `{"@type":"Product",<!-- name -->"name":"A b"}`,
		"semicolon":        `{"@type":"Product","name":"A b"};`,
		"escaped quotes":   `{&quot;@type&quot;:&quot;Product&quot;,&quot;name&quot;:&quot;A b&quot;}`,
		"entity in text":   `{"@type":"Product","name":"A&nbsp;b"}`,
	} {
		objects := page(t, "https://shop.dk/x", ld(s)).JSONLD()
		if len(objects) != 1 {
			t.Errorf("%s: %d objects", name, len(objects))
			continue
		}
		objects[0]["name"] = objects[0].Text("name")
		if show(objects[0]) != want {
			t.Errorf("%s: got %s", name, show(objects[0]))
		}
	}
}

func TestJSONLDCollects(t *testing.T) {
	p := page(t, "https://shop.dk/x", ld(`[{"@type":"A"},{"@graph":[{"@type":"B"},{"@type":["C","Product"]}]}]`)+
		ld(`{"@type":"D"} {"@type":"E"}`)+ld(`broken {`)+ld(``)+
		`<script type="application/ld+json; charset=utf-8">{"@type":"WebPage","mainEntity":{"@type":"F"}}</script>`+
		`<script>{"@type":"X"}</script>`)
	var types []string
	for _, o := range p.JSONLD() {
		types = append(types, show(o["@type"]))
	}
	if got := strings.Join(types, " "); got != `"A" "B" ["C","Product"] "D" "E" "WebPage" "F"` {
		t.Errorf("got %s", got)
	}
	if !p.JSONLD()[2].Is("Product") || !(Object{"@type": "http://schema.org/Product"}).Is("Product") {
		t.Error("Is does not see the type")
	}
}

func TestReferences(t *testing.T) {
	// The page refers to the product and back, which must not loop.
	p := page(t, "https://shop.dk/x", ld(`{"@graph":[
		{"@type":"WebPage","@id":"#page","mainEntity":{"@id":"#p"}},
		{"@type":"Product","@id":"#p","name":"Thing","mainEntityOfPage":{"@id":"#page"},"brand":{"@id":"#b"},"image":{"@id":"#i"},"offers":{"@id":"#o"}},
		{"@type":"Brand","@id":"#b","name":"Acme"},
		{"@type":"ImageObject","@id":"#i","url":"/i.jpg"},
		{"@type":"Offer","@id":"#o","price":5,"priceCurrency":"DKK"}]}`))
	check(t, p, shop.Product{URL: "https://shop.dk/x", Name: "Thing", Brand: "Acme", Image: "https://shop.dk/i.jpg", Price: dkk(500), VATIncluded: true, Stock: shop.StockUnknown}, nil)
}

func TestMainProduct(t *testing.T) {
	const a, b = `{"@type":"Product","name":"Case for Thing","url":"/case","offers":{"price":1}}`, `{"@type":"Product","name":"Thing","url":"/thing/","offers":{"price":2}}`
	tests := []struct {
		name, link, body, want string
	}{
		{"by url", "https://shop.dk/thing?x=1", ld(a) + ld(b), "Thing"},
		{"by title", "https://shop.dk/p/1", "<title>Thing - Shop</title>" + ld(a) + ld(b), "Thing"},
		{"by heading", "https://shop.dk/p/1", "<h1>Case for Thing</h1>" + ld(a) + ld(`{"@type":"Product","name":"Other"}`), "Case for Thing"},
		{"by exact heading", "https://shop.dk/p/1", "<h1>Thing Pro</h1>" + ld(b) + ld(`{"@type":"Product","name":"Thing Pro"}`), "Thing Pro"},
		{"by main entity", "https://shop.dk/p/1", ld(a) + ld(`{"@type":"Product","@id":"#t","name":"Thing"}`) + ld(`{"@type":"WebPage","mainEntity":{"@id":"#t"}}`), "Thing"},
		{"category page", "https://shop.dk/c", "<h1>Things</h1>" + ld(a) + ld(b), ""},
		{"none", "https://shop.dk/c", "<h1>Things</h1>", ""},
	}
	for _, tt := range tests {
		got, ok := page(t, tt.link, tt.body).Product()
		if got.Name != tt.want || ok != (tt.want != "") {
			t.Errorf("%s: got %q, %v, want %q", tt.name, got.Name, ok, tt.want)
		}
	}
}

func TestIdentifiers(t *testing.T) {
	for s, want := range map[string]string{
		`"gtin13":"0619659173104"`:             "0619659173104",
		`"gtin":"619659173104"`:                "619659173104",
		`"gtin14":"00619659173104"`:            "00619659173104",
		`"gtin12":619659173104`:                "619659173104",
		`"gtin8":"96385074"`:                   "96385074",
		`"ean":["5 701234 567890"]`:            "5701234567890",
		`"gtin13":"","gtin":"4006381333931"`:   "4006381333931",
		`"gtin13":"N/A"`:                       "",
		`"gtin13":"0000000000000"`:             "",
		`"gtin13":null,"gtin12":"61965917310"`: "61965917310",
	} {
		got, _ := page(t, "https://shop.dk/x", ld(`{"@type":"Product",`+s+`}`)).Product()
		if got.EAN != want {
			t.Errorf("%s: got %q, want %q", s, got.EAN, want)
		}
	}
	for s, want := range map[string]string{
		`"brand":"Acme &amp; Co"`:                                 "Acme & Co",
		`"brand":{"@type":"Brand","name":" Acme "}`:               "Acme",
		`"brand":[{"name":"Acme"},{"name":"B"}]`:                  "Acme",
		`"manufacturer":{"@type":"Organization","name":"Acme"}`:   "Acme",
		`"brand":{"@type":"Brand","name":""},"manufacturer":"Ac"`: "Ac",
	} {
		got, _ := page(t, "https://shop.dk/x", ld(`{"@type":"Product",`+s+`}`)).Product()
		if got.Brand != want {
			t.Errorf("%s: got %q, want %q", s, got.Brand, want)
		}
	}
}

// offer parses the first offer of a product with the given offers.
func offer(t *testing.T, link, offers string) Offer {
	t.Helper()
	got, _ := page(t, link, ld(`{"@type":"Product","name":"x","offers":`+offers+`}`)).Product()
	if len(got.Offers) == 0 {
		t.Fatalf("no offers in %s", offers)
	}
	return got.Offers[0]
}

func TestOfferPrice(t *testing.T) {
	tests := []struct {
		name, offers string
		minor        int64 // 0 means none
		from         bool
		vat          string
	}{
		{"number", `{"price":351,"priceCurrency":"DKK"}`, 35100, false, "null"},
		{"text in danish", `{"price":"1.234,50 kr.","priceCurrency":"DKK"}`, 123450, false, "null"},
		{"no currency on a .dk shop", `{"price":"351.00"}`, 35100, false, "null"},
		{"currency as a sign", `{"price":"351.00","priceCurrency":"kr."}`, 35100, false, "null"},
		{"zero is no price", `{"price":0,"priceCurrency":"DKK"}`, 0, false, "null"},
		{"empty", `{"price":"","priceCurrency":"DKK"}`, 0, false, "null"},
		{"specification", `{"priceSpecification":{"price":100,"priceCurrency":"DKK","valueAddedTaxIncluded":true}}`, 10000, false, "true"},
		{"specification without vat", `{"priceSpecification":{"price":100,"priceCurrency":"DKK","valueAddedTaxIncluded":"false"}}`, 10000, false, "false"},
		{"with vat beats without", `{"priceSpecification":[{"price":100,"valueAddedTaxIncluded":false},{"price":125,"valueAddedTaxIncluded":true}]}`, 12500, false, "true"},
		{"specification explains the price", `{"price":100,"priceSpecification":[{"price":100,"valueAddedTaxIncluded":false},{"price":125,"valueAddedTaxIncluded":true}]}`, 10000, false, "false"},
		{"flag on the offer", `{"price":100,"valueAddedTaxIncluded":false}`, 10000, false, "false"},
		{"list price is skipped", `{"priceSpecification":[{"price":200,"priceType":"https://schema.org/ListPrice"},{"price":150}]}`, 15000, false, "null"},
		{"strikethrough is skipped", `{"priceSpecification":[{"price":200,"priceType":"https://schema.org/StrikethroughPrice"},{"price":150,"priceType":"https://schema.org/SalePrice"}]}`, 15000, false, "null"},
		{"member price is skipped", `{"priceSpecification":[{"price":90,"validForMemberTier":{"@type":"MemberProgramTier"}},{"price":150}]}`, 15000, false, "null"},
		{"unit price is skipped", `{"priceSpecification":[{"price":9,"referenceQuantity":{"value":1,"unitCode":"KGM"}},{"price":150}]}`, 15000, false, "null"},
		{"bulk price is skipped", `{"priceSpecification":[{"price":90,"eligibleQuantity":{"minValue":10}},{"price":150,"eligibleQuantity":{"minValue":1}}]}`, 15000, false, "null"},
		{"aggregate, one price", `{"@type":"AggregateOffer","lowPrice":"99.00","highPrice":"99","priceCurrency":"DKK","offerCount":3}`, 9900, false, "null"},
		{"aggregate, range", `{"@type":"AggregateOffer","lowPrice":"99.00","highPrice":"149.00","priceCurrency":"DKK"}`, 9900, true, "null"},
		{"aggregate, only low", `{"@type":"AggregateOffer","lowPrice":"99.00","priceCurrency":"DKK"}`, 9900, false, "null"},
		{"aggregate, low of many", `{"@type":"AggregateOffer","lowPrice":"99.00","offerCount":"4"}`, 9900, true, "null"},
		{"aggregate with offers", `{"@type":"AggregateOffer","lowPrice":"9","offers":[{"@type":"Offer","price":"120"}]}`, 12000, false, "null"},
	}
	for _, tt := range tests {
		got := offer(t, "https://shop.dk/x", tt.offers)
		var minor int64
		if got.Price != nil {
			minor = got.Price.Minor
			if got.Price.Currency != "DKK" {
				t.Errorf("%s: currency %s", tt.name, got.Price.Currency)
			}
		}
		if minor != tt.minor || got.From != tt.from || show(got.VATIncluded) != tt.vat {
			t.Errorf("%s: got %d, from %v, vat %s", tt.name, minor, got.From, show(got.VATIncluded))
		}
	}
	if got := offer(t, "https://shop.com/x", `{"price":"351.00"}`); got.Price != nil {
		t.Errorf("a price without currency outside .dk became %v", got.Price)
	}
	if got := offer(t, "https://shop.com/x", `{"price":"€351.00"}`); got.Price == nil || got.Price.Currency != "EUR" {
		t.Errorf("the currency in the price was missed: %v", got.Price)
	}
}

func TestShipping(t *testing.T) {
	rate := func(value, country, label string) string {
		s := `{"shippingRate":{"value":` + value + `,"currency":"DKK"}`
		if country != "" {
			s += `,"shippingDestination":{"addressCountry":` + country + `}`
		}
		if label != "" {
			s += `,"shippingLabel":"` + label + `"`
		}
		return s + `}`
	}
	tests := []struct {
		name    string
		details []string
		want    *shop.Money
	}{
		{"none", nil, nil},
		{"one", []string{rate(`"39.00"`, `"DK"`, "")}, dkk(3900)},
		{"free", []string{rate(`0`, `"DK"`, "")}, dkk(0)},
		{"no country", []string{rate(`49`, "", "")}, dkk(4900)},
		{"other country", []string{rate(`49`, `"SE"`, "")}, nil},
		{"country in a list", []string{rate(`49`, `["SE","DK"]`, "")}, dkk(4900)},
		{"country as an object", []string{rate(`49`, `{"@type":"Country","name":"Danmark"}`, "")}, dkk(4900)},
		{"denmark beats unknown", []string{rate(`29`, "", ""), rate(`49`, `"DK"`, "")}, dkk(4900)},
		{"collection is skipped", []string{rate(`0`, `"DK"`, "Afhentning i butik"), rate(`29`, `"DK"`, "GLS pakkeshop"), rate(`49`, `"DK"`, "GLS")}, dkk(4900)},
		{"only collection", []string{rate(`0`, `"DK"`, "Click & Collect")}, nil},
		{"home delivery is preferred", []string{rate(`39`, `"DK"`, "Standard"), rate(`59`, `"DK"`, "Hjemmelevering"), rate(`99`, `"DK"`, "Hjemmelevering aften")}, dkk(5900)},
		{"cheapest without labels", []string{rate(`59`, `"DK"`, ""), rate(`39`, `"DK"`, "")}, dkk(3900)},
		{"free beside paid is probably collection", []string{rate(`0`, `"DK"`, ""), rate(`39`, `"DK"`, "")}, dkk(3900)},
		{"free beside paid, other order", []string{rate(`39`, `"DK"`, ""), rate(`0`, `"DK"`, "")}, dkk(3900)},
		{"free home delivery", []string{rate(`39`, `"DK"`, "Hjemmelevering"), rate(`0`, `"DK"`, "Gratis hjemmelevering")}, dkk(0)},
		{"does not ship", []string{`{"doesNotShip":true,"shippingRate":{"value":1,"currency":"DKK"}}`}, nil},
	}
	for _, tt := range tests {
		got := offer(t, "https://shop.dk/x", `{"price":1,"shippingDetails":[`+strings.Join(tt.details, ",")+`]}`)
		if show(got.Shipping) != show(tt.want) {
			t.Errorf("%s: got %s, want %s", tt.name, show(got.Shipping), show(tt.want))
		}
	}
}

func TestMainOffer(t *testing.T) {
	body := ld(`{"@type":"Product","name":"x","offers":[
		{"price":50,"itemCondition":"https://schema.org/UsedCondition","availability":"InStock"},
		{"price":80,"availability":"OutOfStock"},
		{"price":100,"availability":"InStock"},
		{"price":95,"itemCondition":"https://schema.org/NewCondition","availability":"InStock"}]}`)
	got, err := page(t, "https://shop.dk/x", body).ShopProduct()
	if err != nil || got.Price == nil || got.Price.Minor != 9500 {
		t.Errorf("got %s, %v", show(got), err)
	}
}

func TestPartialPages(t *testing.T) {
	const link = "https://shop.dk/x"
	og := `<meta property="og:title" content="HBVCAM &amp; module"><meta property="og:image" content="//cdn.example/a.jpg">`

	check(t, page(t, link, og), shop.Product{URL: link, Name: "HBVCAM & module", Image: "https://cdn.example/a.jpg", VATIncluded: true, Stock: shop.StockUnknown}, shop.ErrPartial)

	check(t, page(t, link, og+`<meta property="product:price:amount" content="99.50"><meta property="product:price:currency" content="DKK">
		<meta property="product:availability" content="in stock"><meta property="product:brand" content="HB">`),
		shop.Product{URL: link, Name: "HBVCAM & module", Brand: "HB", Image: "https://cdn.example/a.jpg", Price: dkk(9950), VATIncluded: true, Stock: shop.StockIn}, nil)

	// A price range is not a price.
	check(t, page(t, link, ld(`{"@type":"Product","name":"x","offers":{"@type":"AggregateOffer","lowPrice":1,"highPrice":2}}`)),
		shop.Product{URL: link, Name: "x", VATIncluded: true, Stock: shop.StockUnknown}, shop.ErrPartial)

	// Several products and none of them the main one: no price is taken.
	check(t, page(t, link, `<meta property="og:title" content="All cameras"><meta property="product:price:amount" content="5">`+
		ld(`[{"@type":"Product","name":"a","offers":{"price":1}},{"@type":"Product","name":"b","offers":{"price":2}}]`)),
		shop.Product{URL: link, Name: "All cameras", VATIncluded: true, Stock: shop.StockUnknown}, shop.ErrPartial)

	check(t, page(t, link, `<p>Hello</p>`), shop.Product{}, shop.ErrNotProduct)
}

func TestVATExcluded(t *testing.T) {
	got, err := page(t, "https://shop.dk/x", ld(`{"@type":"Product","name":"x","offers":{"priceSpecification":{"price":100,"valueAddedTaxIncluded":false}}}`)).ShopProduct()
	if err != nil || got.VATIncluded {
		t.Errorf("got %s, %v", show(got), err)
	}
}

func TestCanonical(t *testing.T) {
	const link = "https://www.shop.dk/p/1?variant=2&utm_source=a&gclid=b#reviews"
	for canonical, want := range map[string]string{
		"":                         "https://www.shop.dk/p/1?variant=2",
		"https://shop.dk/p/one":    "https://shop.dk/p/one",
		"/p/one?utm_medium=x":      "https://www.shop.dk/p/one",
		"https://www.shop.dk/":     "https://www.shop.dk/p/1?variant=2",
		"https://evil.example/p/1": "https://www.shop.dk/p/1?variant=2",
		"javascript:alert(1)":      "https://www.shop.dk/p/1?variant=2",
	} {
		if got := page(t, link, `<link rel="canonical" href="`+canonical+`">`).Canonical().String(); got != want {
			t.Errorf("canonical %q: got %s, want %s", canonical, got, want)
		}
	}
}

func TestCleanURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://a.dk/x":                                     "https://a.dk/x",
		"https://a.dk/x?":                                    "https://a.dk/x",
		"https://a.dk/x?b=2&a=1&UTM_Source=q":                "https://a.dk/x?b=2&a=1",
		"https://a.dk/x?spm=1.2&scm=3&aff_platform=p&id=4#f": "https://a.dk/x?id=4",
	} {
		u, _ := url.Parse(in)
		if got := CleanURL(u).String(); got != want {
			t.Errorf("CleanURL(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestHTMLHelpers(t *testing.T) {
	p := page(t, "https://shop.dk/a/b", `<html><head><title>T</title><base href="/base/"></head><body>
		<style>x{}</style><script>var x</script>
		<table><tr><td>EAN:</td><td class="value big">0763649079409</td></tr></table>
		<p>2<b>.843</b>,00&nbsp;kr.</p>
		<a href="p/1">One <i>two</i></a> <a href="javascript:void(0)">no</a> <a href="mailto:a@b.c">no</a> <a>no</a></body></html>`)
	if got := p.Text(); got != "EAN: 0763649079409 2.843,00 kr. One two no no no" {
		t.Errorf("Text() = %q", got)
	}
	links := p.Links()
	if len(links) != 1 || links[0].URL.String() != "https://shop.dk/base/p/1" || links[0].Text != "One two" {
		t.Errorf("Links() = %v", links)
	}
	cells := p.Find(func(n *html.Node) bool { return HasClass(n, "value") })
	if len(cells) != 1 || Text(cells[0]) != "0763649079409" || Attr(cells[0], "class") != "value big" {
		t.Errorf("Find() = %v", cells)
	}
}

func FuzzShopProduct(f *testing.F) {
	f.Add(ld(bambu))
	f.Add(`<div itemscope itemtype="Product"><b itemprop="offers" itemscope><i itemprop="price">1.2,3`)
	f.Add(ld(`{"@id":"a","mainEntity":{"@id":"a"},"@type":"Product","name":"x","offers":[{"@id":"a"},{"@id":"a"}],"hasVariant":{"@id":"a"}}`))
	f.Add(ld(`{"a":"\`))
	f.Fuzz(func(t *testing.T, body string) {
		u, _ := url.Parse("https://shop.dk/x")
		p, err := Parse([]byte(body), u)
		if err != nil {
			return
		}
		if got, err := p.ShopProduct(); err == nil && got.Price == nil && len(got.Variants) == 0 {
			t.Errorf("no price and no error: %+v", got)
		}
	})
}
