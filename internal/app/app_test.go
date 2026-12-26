package app

import (
	"errors"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/currency"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/power"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	cardLink   = "https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance-microSDSD-100MBs-128GB/2773177"
	driveLink  = "https://www.csmegastore.dk/i/9150907/ironwolf-8tb-nas-3-5in-5400rpm-6gb-s-sata-256mb"
	supplyLink = "https://dk.farnell.com/mean-well/uhp-350-24/power-supply-ac-dc-24v-14-6a/dp/3002717"
	cameraLink = "https://www.aliexpress.com/item/1005009244465273.html"
)

var (
	card = shop.Product{
		URL: cardLink, Name: "SanDisk High Endurance microSDXC 128GB", Brand: "SanDisk", EAN: "0619659173104", MPN: "SDSQQNR-128G-GN6IA",
		Price: dkk(35100), VATIncluded: true, Stock: shop.StockIn, Delivery: "1-2 hverdage", Shipping: dkk(4500),
	}
	cardElsewhere = shop.Product{
		URL: "https://www.computersalg.dk/i/551/sandisk", Name: "SanDisk High Endurance 128 GB microSDXC", Brand: "SanDisk", EAN: "619659173104",
		Price: dkk(29200), VATIncluded: true, Stock: shop.StockIn,
	}
)

// --- The four cases from the spec ---

func TestSpecMemoryCard(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	i := w.add(cardLink)
	if i.Status != statusReady || i.Priority != Now || i.Quantity != 1 || i.Best.ShopID != "computersalg" || i.Best.PriceDKK != 29200 {
		t.Fatal(describeItem(i))
	}
	o := at(t, i, "computersalg")
	if o.State != store.Accepted || *o.MatchReason != "Same barcode" || *at(t, i, "proshop").PriceDKK != 35100 {
		t.Error(describeItem(i))
	}
	if s := searched(i); s["computersalg"] != store.Found || s["power"] != store.None || len(s) != 2 {
		t.Errorf("searched %v", s)
	}
}

func TestSpecDrive(t *testing.T) {
	w := newWorld(t)
	w.computersalg.put(shop.Product{URL: driveLink, Name: "Seagate IronWolf 8TB NAS 3.5in", Brand: "Seagate", EAN: "8719706020282", MPN: "ST8000VN002",
		Price: dkk(284300), VATIncluded: true, Stock: shop.StockIn})
	w.proshop.put(shop.Product{URL: "https://www.proshop.dk/Harddisk/3230115", Name: "Seagate IronWolf 8TB", Brand: "Seagate", EAN: "8719706020282",
		MPN: "ST8000VN002", Price: dkk(315600), VATIncluded: true, Stock: shop.StockOut})
	i := w.add(driveLink)
	if o := at(t, i, "proshop"); o.State != store.Accepted || o.Stock != shop.StockOut {
		t.Error(describeItem(i))
	}
	p := w.plan()
	if len(p.Orders) != 1 || p.Orders[0].ShopID != "computersalg" || p.TotalDKK != 284300 || p.Orders[0].ShippingSource != "rule" || !p.Proven {
		t.Errorf("plan: %+v", p)
	}
}

func TestSpecPowerSupplyWithoutKey(t *testing.T) {
	w := newWorld(t)
	w.farnell.put(shop.Product{URL: supplyLink, Name: "Mean Well UHP-350-24", Brand: "Mean Well", MPN: "UHP-350-24", VATIncluded: false})
	w.farnell.fail(supplyLink, errors.Join(shop.ErrPartial, shop.ErrNeedsKey))
	w.computersalg.put(shop.Product{URL: "https://www.computersalg.dk/i/669/uhp", Name: "MEAN WELL UHP-350-24 strømforsyning", Brand: "MEAN WELL",
		MPN: "UHP-350-24", EAN: "2000000381237", Price: dkk(65300), VATIncluded: true, Stock: shop.StockIn})
	i := w.add(supplyLink)
	if o := at(t, i, "computersalg"); o.State != store.Accepted || *o.MatchReason != "Same brand and part number" {
		t.Error(describeItem(i))
	}
	if i.EAN != nil {
		t.Errorf("a barcode the shop made up was learned: %s", *i.EAN)
	}
	if o := at(t, i, "farnell"); o.PriceDKK != nil || o.Error == nil || !strings.Contains(*o.Error, "key") {
		t.Error(describeItem(i))
	}
	if i.Status != statusReady || i.Best.PriceDKK != 65300 || len(w.farnell.queries()) != 0 {
		t.Error(describeItem(i))
	}

	// With a key, Farnell gives a price without VAT.
	w.farnell.put(shop.Product{URL: supplyLink, Name: "UHP-350-24 Power Supply", Brand: "MEAN WELL", MPN: "UHP-350-24", Price: dkk(49843),
		Shipping: dkk(9000), VATIncluded: false, Stock: shop.StockIn})
	w.pass(time.Minute)
	if err := w.SetKey(t.Context(), "farnell", "abcdefgh12345678"); err != nil {
		t.Fatal(err)
	}
	until(t, "Farnell is read with the key", func() bool { return at(t, w.item(i.ID), "farnell").PriceDKK != nil })
	o := at(t, w.item(i.ID), "farnell")
	if *o.PriceDKK != 62304 || !o.VATAdded || *o.ShippingDKK != 11250 || *o.Original != *dkk(49843) || o.VAT != vatAdded || o.Error != nil {
		t.Errorf("with a key: %+v", o)
	}
	s, err := w.Settings(t.Context())
	if err != nil || !s.Keys["farnell"].Set || *s.Keys["farnell"].Hint != "…5678" {
		t.Errorf("settings: %+v, %v", s.Keys, err)
	}
}

func TestSpecCameraModule(t *testing.T) {
	w := newWorld(t)
	w.pictures["https://img.example/1.jpg"] = []byte("\xff\xd8\xff\xe0")
	w.ali.put(shop.Product{URL: cameraLink, Name: "HBVCAM camera module", Image: "https://img.example/1.jpg", VATIncluded: true, Stock: shop.StockUnknown})
	w.ali.fail(cameraLink, shop.ErrPartial)
	i := w.add(cameraLink)
	if i.Status != statusNeedsPrice || i.Group != shop.GroupAliExpress || i.ImageURL == nil || len(i.SearchedShops) != 0 || i.Offers[0].Error != nil {
		t.Fatal(describeItem(i))
	}
	i, err := w.ChangeOffer(t.Context(), i.Offers[0].ID, OfferChange{PriceDKK: Value[int64]{true, ptr[int64](8950)}})
	if err != nil {
		t.Fatal(err)
	}
	if o := i.Offers[0]; i.Status != statusReady || !o.Manual || *o.PriceDKK != 8950 || !o.PriceAt.Equal(w.now()) {
		t.Error(describeItem(i))
	}
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; *o.PriceDKK != 8950 || !o.Manual || o.Error != nil {
		t.Errorf("after a refresh: %+v", o)
	}
	p, err := w.Plan(t.Context())
	if err != nil || len(p.Groups) != 2 || p.Groups[0].Group != shop.GroupCompare || p.Groups[1].TotalDKK != 8950+5000 || !p.Groups[1].Estimate {
		t.Errorf("plan: %+v, %v", p, err)
	}
}

// --- Adding ---

func TestAddingTwice(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for range 5 {
		wg.Go(func() {
			_, is, err := w.Add(t.Context(), NewItem{URL: cardLink})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Error(err)
			}
			if is {
				created++
			}
		})
	}
	wg.Wait()
	if created != 1 || w.proshop.readCount(cardLink) != 1 {
		t.Errorf("made %d items with %d reads", created, w.proshop.readCount(cardLink))
	}
	items, err := w.Items(t.Context())
	if err != nil || len(items) != 1 {
		t.Fatalf("%d items, %v", len(items), err)
	}
	w.settled(items[0].ID)

	// The same product through the link of another shop is the same item.
	i, is, err := w.Add(t.Context(), NewItem{URL: cardElsewhere.URL})
	if err != nil || is || i.ID != items[0].ID {
		t.Errorf("made=%v %v", is, err)
	}
}

func TestSameProductFromAnotherShopJoinsTheItem(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink) // not found at Computersalg yet
	w.computersalg.put(cardElsewhere)
	j, created, err := w.Add(t.Context(), NewItem{URL: cardElsewhere.URL})
	if err != nil || created || j.ID != i.ID || j.OfferCount != 2 || *at(t, j, "computersalg").MatchReason != reasonYou {
		t.Errorf("created=%v err=%v %s", created, err, describeItem(j))
	}
}

func TestAddErrors(t *testing.T) {
	w := newWorld(t)
	at := func(host string) string { return "https://" + host + "/x" }
	w.any.fail(at("blocked.dk"), shop.ErrBlocked)
	w.any.fail(at("page.dk"), shop.ErrNotProduct)
	w.any.fail(at("home.dk"), fetch.ErrForbidden)
	w.any.fail(at("down.dk"), errors.New("connection refused"))
	w.any.fail(at("busy.dk"), &fetch.BackoffError{Host: "busy.dk", Until: w.now().Add(time.Hour)})
	w.any.fail(at("empty.dk"), shop.ErrPartial)
	for link, want := range map[string]string{
		at("blocked.dk"): CodeBlocked, at("page.dk"): CodeNotProduct, at("gone.dk"): CodeNotProduct, at("home.dk"): CodeInvalid,
		at("down.dk"): CodeUnreachable, at("busy.dk"): CodeUnreachable, at("empty.dk"): CodeNotProduct,
		"": CodeInvalid, "ftp://a.dk/x": CodeInvalid, "javascript:alert(1)": CodeInvalid, "two words.dk": CodeInvalid,
		"https://user:pass@a.dk/": CodeInvalid, "https://localhost/": CodeInvalid, "https://a.dk/" + strings.Repeat("x", 3000): CodeInvalid,
	} {
		if _, _, err := w.Add(t.Context(), NewItem{URL: link}); code(err) != want {
			t.Errorf("%.40s: got %v, want %s", link, err, want)
		}
	}
	if items, _ := w.Items(t.Context()); len(items) != 0 {
		t.Errorf("%d items were made", len(items))
	}
}

func TestAddPart(t *testing.T) {
	w := newWorld(t)
	link := "https://blocked.dk/anker/a80e"
	w.any.put(shop.Product{URL: link, Brand: "Anker", MPN: "A80E2G11"})
	w.any.fail(link, shop.ErrBlocked)
	i := w.add(link)
	if i.Name != "Anker A80E2G11" || i.Status != statusNeedsPrice || i.Offers[0].ShopID != "web:blocked.dk" || i.Offers[0].ShopName != "blocked.dk" {
		t.Error(describeItem(i))
	}
}

func TestAddByHand(t *testing.T) {
	w := newWorld(t)
	w.computersalg.put(cardElsewhere)
	i, created, err := w.Add(t.Context(), NewItem{
		Name: " SanDisk  High Endurance 128GB ", Brand: "SanDisk", EAN: "619659173104", ShopName: "Elgiganten",
		URL: "https://www.elgiganten.dk/product/1", PriceDKK: ptr[int64](39900), ShippingDKK: ptr[int64](0), Quantity: ptr[int64](2), Priority: ptr(Later),
	})
	if err != nil || !created {
		t.Fatal(created, err)
	}
	i = w.settled(i.ID)
	o := at(t, i, "web:elgiganten.dk")
	if i.Name != "SanDisk High Endurance 128GB" || i.Quantity != 2 || i.Priority != Later || !o.Manual || o.ShopName != "Elgiganten" || *o.ShippingDKK != 0 {
		t.Error(describeItem(i))
	}
	if i.Best.ShopID != "computersalg" {
		t.Error("it was not searched for: " + describeItem(i))
	}
	// A shop with a connector is that shop, whatever Marc calls it.
	j, _, err := w.Add(t.Context(), NewItem{Name: "Mouse", ShopName: "Proshop.dk", URL: "https://www.proshop.dk/Mus/1", PriceDKK: ptr[int64](100)})
	if err != nil || j.Offers[0].ShopID != "proshop" {
		t.Error(describeItem(j), err)
	}
	// Without a shop, it is only a wish.
	k, _, err := w.Add(t.Context(), NewItem{Name: "Something"})
	if err != nil || len(k.Offers) != 0 {
		t.Error(describeItem(k), err)
	}
	for name, n := range map[string]NewItem{
		"no name":            {Name: "   "},
		"a price of zero":    {Name: "x", ShopName: "y", PriceDKK: ptr[int64](0)},
		"a negative price":   {Name: "x", ShopName: "y", PriceDKK: ptr[int64](-1)},
		"an absurd price":    {Name: "x", ShopName: "y", PriceDKK: ptr[int64](1 << 60)},
		"a price nowhere":    {Name: "x", PriceDKK: ptr[int64](1)},
		"a bad barcode":      {Name: "x", EAN: "12"},
		"none of it":         {Name: "x", Quantity: ptr[int64](0)},
		"too many":           {Name: "x", Quantity: ptr[int64](1000)},
		"an unknown urgency": {Name: "x", Priority: ptr("never")},
		"a bad picture":      {Name: "x", ImageURL: "file:///etc/passwd"},
	} {
		if _, _, err := w.Add(t.Context(), n); code(err) != CodeInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestShortLinkUsesTheBetterReader(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	short := card
	short.Brand, short.ShopID = "", "web:proshop.dk"
	w.any.mu.Lock()
	w.any.pages["https://short.dk/abc"] = short
	w.any.mu.Unlock()
	if i := w.add("https://short.dk/abc"); i.Offers[0].ShopID != "proshop" || i.Brand == nil {
		t.Error(describeItem(i))
	}
}

// --- Matching ---

func TestShopsAreIndependent(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	for name, fail := range map[string]func(shop.Query) ([]shop.Product, error){
		"an error": func(shop.Query) ([]shop.Product, error) { return nil, shop.ErrBlocked },
		"a crash":  func(shop.Query) ([]shop.Product, error) { panic("bad page") },
	} {
		t.Run(name, func(t *testing.T) {
			w.power.results = fail
			i := w.add(cardLink)
			if s := searched(i); s["power"] != store.Failed || s["computersalg"] != store.Found {
				t.Errorf("searched %v", s)
			}
			if err := w.DeleteItem(t.Context(), i.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
	s, err := w.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range s.Shops {
		if (v.LastError != nil) != (v.ID == "power") {
			t.Errorf("%s: %v", v.ID, value(v.LastError))
		}
	}
}

func TestFailedSearchIsTriedAgain(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.power.results = func(shop.Query) ([]shop.Product, error) { return nil, power.ErrNotReady }
	i := w.add(cardLink)
	if s := searched(i); s["power"] != store.Failed {
		t.Fatal(describeItem(i))
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(w.power.queries()); n != 1 {
		t.Fatalf("asked %d times at once", n)
	}
	w.pass(retrySearchAfter)
	until(t, "the second try", func() bool { return len(w.power.queries()) == 2 })
	w.settled(i.ID)
	w.restart()
	w.power.mu.Lock()
	w.power.results = func(shop.Query) ([]shop.Product, error) {
		p := cardElsewhere
		p.URL = "https://www.power.dk/p-7/"
		return []shop.Product{p}, nil
	}
	w.power.mu.Unlock()
	w.pass(2 * retrySearchAfter)
	until(t, "the third try finds it", func() bool { return searched(w.item(i.ID))["power"] == store.Found })
}

func TestLearnedBarcodeIsUsedElsewhere(t *testing.T) {
	w := newWorld(t)
	link := "https://www.proshop.dk/x/1"
	w.proshop.put(shop.Product{URL: link, Name: "Logitech MX Master 3S", Brand: "Logitech", MPN: "910-006559", Price: dkk(74900), VATIncluded: true})
	found := shop.Product{URL: "https://www.computersalg.dk/i/1/x", Name: "Logitech MX Master 3S", Brand: "Logitech", MPN: "910-006559",
		EAN: "5099206103726", Price: dkk(73900), VATIncluded: true}
	w.computersalg.gate = make(chan struct{})
	w.computersalg.put(found)
	// Power only knows the barcode.
	w.power.put(shop.Product{URL: "https://www.power.dk/p-1/", Name: "Trådløs mus", EAN: "5099206103726", Price: dkk(69900), VATIncluded: true})
	i, _, err := w.Add(t.Context(), NewItem{URL: link})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "Power finds nothing at first", func() bool { return searched(w.item(i.ID))["power"] == store.None })
	close(w.computersalg.gate)
	until(t, "Power is asked again", func() bool { return searched(w.item(i.ID))["power"] == store.Found })
	i = w.settled(i.ID)
	if i.EAN == nil || *i.EAN != "5099206103726" || at(t, i, "power").State != store.Accepted {
		t.Error(describeItem(i))
	}
	if n := len(w.computersalg.queries()); n != 1 {
		t.Errorf("Computersalg was asked %d times", n)
	}

	// If Marc says that the source was wrong, its barcode goes too.
	i, err = w.ChangeOffer(t.Context(), at(t, i, "computersalg").ID, OfferChange{State: ptr(store.Rejected)})
	if err != nil || i.EAN != nil {
		t.Error(describeItem(i), err)
	}
}

func suggestion(w *world) (Item, Offer) {
	w.t.Helper()
	link := "https://www.proshop.dk/x/2"
	w.proshop.put(shop.Product{URL: link, Name: "Anker 543 USB-C kabel 1.8 m sort", Brand: "Anker", Price: dkk(11900), VATIncluded: true, Stock: shop.StockIn})
	similar := shop.Product{URL: "https://www.power.dk/p-2/", Name: "Anker 543 USB-C kabel 1.8 m sort bio", Brand: "Anker", MPN: "A80E2G11",
		EAN: "0194644098537", Price: dkk(9900), VATIncluded: true, Stock: shop.StockIn}
	w.power.put(similar)
	w.power.mu.Lock()
	w.power.results = func(shop.Query) ([]shop.Product, error) { return []shop.Product{similar}, nil }
	w.power.mu.Unlock()
	i := w.add(link)
	o := at(w.t, i, "power")
	if o.State != store.Suggested || i.SuggestionCount != 1 || i.OfferCount != 1 || i.Best.ShopID != "proshop" {
		w.t.Fatal(describeItem(i))
	}
	return i, o
}

func TestRejectedSuggestionStaysAway(t *testing.T) {
	w := newWorld(t)
	i, o := suggestion(w)
	if p := w.plan(); p.TotalDKK != 11900+5000 {
		t.Errorf("a suggestion is used in the plan: %+v", p)
	}
	i, err := w.ChangeOffer(t.Context(), o.ID, OfferChange{State: ptr(store.Rejected)})
	if err != nil || i.SuggestionCount != 0 {
		t.Fatal(describeItem(i), err)
	}
	search := func() Item {
		t.Helper()
		if _, err := w.SearchItem(t.Context(), i.ID); err != nil {
			t.Fatal(err)
		}
		return w.settled(i.ID)
	}
	if i = search(); i.SuggestionCount != 0 || at(t, i, "power").State != store.Rejected {
		t.Error("after searching again: " + describeItem(i))
	}
	// Also when the offer itself is gone, and after a restart.
	if _, err := w.DeleteOffer(t.Context(), o.ID); err != nil {
		t.Fatal(err)
	}
	w.restart()
	if i = search(); len(i.Offers) != 1 || searched(i)["power"] != store.None {
		t.Error("after deleting it: " + describeItem(i))
	}
	// Other codes do not change the answer either.
	if _, err := w.ChangeItem(t.Context(), i.ID, ItemChange{EAN: ptr("0194644098537")}); err != nil {
		t.Fatal(err)
	}
	if i = w.settled(i.ID); len(i.Offers) != 1 {
		t.Error("after typing its barcode: " + describeItem(i))
	}
}

func TestAcceptedSuggestion(t *testing.T) {
	w := newWorld(t)
	i, o := suggestion(w)
	w.computersalg.put(shop.Product{URL: "https://www.computersalg.dk/i/3/x", Name: "Anker 543", EAN: "194644098537", Price: dkk(8900), VATIncluded: true})
	if _, err := w.ChangeOffer(t.Context(), o.ID, OfferChange{State: ptr(store.Accepted)}); err != nil {
		t.Fatal(err)
	}
	until(t, "the new barcode finds it at Computersalg", func() bool { return w.item(i.ID).OfferCount == 3 })
	i = w.settled(i.ID)
	if i.Best.ShopID != "computersalg" || i.EAN == nil || i.MPN == nil {
		t.Error(describeItem(i))
	}
	// Changing the item to something else keeps Marc's answer, but not the app's own.
	if _, err := w.ChangeItem(t.Context(), i.ID, ItemChange{EAN: ptr("5099206103726"), MPN: ptr("910-006559")}); err != nil {
		t.Fatal(err)
	}
	i = w.settled(i.ID)
	if at(t, i, "power").State != store.Accepted || i.OfferCount != 2 {
		t.Error("after other codes: " + describeItem(i))
	}
}

func TestSearchIsNotForEverything(t *testing.T) {
	w := newWorld(t)
	w.bambu.put(shop.Product{URL: "https://eu.store.bambulab.com/products/hotend", Name: "Hotend", Price: &shop.Money{Minor: 1000, Currency: "EUR"}, VATIncluded: true})
	i := w.add("https://eu.store.bambulab.com/products/hotend")
	if _, err := w.SearchItem(t.Context(), i.ID); code(err) != CodeInvalid || len(i.SearchedShops) != 0 {
		t.Error(describeItem(i), err)
	}
}

// --- Variants ---

func TestVariants(t *testing.T) {
	w := newWorld(t)
	link := "https://eu.store.bambulab.com/products/pla-basic"
	w.pictures["https://img.example/black.jpg"] = []byte("\xff\xd8\xff\xe0")
	page := shop.Product{URL: link, Name: "PLA Basic", Brand: "Bambu Lab", VATIncluded: true, Stock: shop.StockUnknown, Variants: []shop.Variant{
		{ID: "1", Name: "Black", URL: link + "?id=1", Price: eur(2100), Stock: shop.StockIn, Image: "https://img.example/black.jpg"},
		{ID: "2", Name: "White", URL: link + "?id=2", Price: eur(2500), Stock: shop.StockOut},
	}}
	w.bambu.put(page)
	black := shop.Product{URL: link + "?id=1", Name: "PLA Basic", Variant: "Black", Price: eur(1900), VATIncluded: true, Stock: shop.StockIn}
	w.bambu.put(black)

	i := w.add(link)
	if i.Status != statusNeedsVariant || len(i.Variants) != 2 || *i.Variants[0].PriceDKK != 15667 {
		t.Fatalf("%s %+v", describeItem(i), i.Variants)
	}
	p, err := w.Plan(t.Context())
	if err != nil || len(p.Groups) != 2 || len(p.Groups[1].Unavailable) != 1 || p.Groups[1].Unavailable[0].Reason != statusNeedsVariant {
		t.Fatalf("plan: %+v, %v", p, err)
	}
	if again := w.add(link); again.ID != i.ID {
		t.Error("the link made a second item while a choice was open")
	}
	if _, err := w.ChooseVariant(t.Context(), i.ID, "9"); code(err) != CodeInvalid {
		t.Error(err)
	}
	i, err = w.ChooseVariant(t.Context(), i.ID, "1")
	if err != nil {
		t.Fatal(err)
	}
	o := i.Offers[0]
	if i.Status != statusReady || *o.Variant != "Black" || *o.PriceDKK != 15667 || o.Original.Minor != 2100 || o.URL != link+"?id=1" || i.ImageURL == nil {
		t.Error(describeItem(i))
	}
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; *o.PriceDKK != 14175 || len(w.item(i.ID).Variants) != 2 {
		t.Errorf("after a refresh: %+v", o)
	}

	// Marc wants another colour as well: the same link is now a new item.
	j := w.add(link)
	if j.ID == i.ID || j.Status != statusNeedsVariant {
		t.Error(describeItem(j))
	}
	// And he can change his mind.
	i, err = w.ChooseVariant(t.Context(), i.ID, "2")
	if err != nil || !i.OutOfStock || *i.Offers[0].Variant != "White" {
		t.Error(describeItem(i), err)
	}
	// If the shop drops the variant, its link shows the list again.
	gone := page
	gone.URL, gone.Variants = link+"?id=2", page.Variants[:1]
	w.bambu.put(gone)
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; o.Stock != shop.StockOut || *o.PriceDKK != 18651 {
		t.Errorf("a variant that is gone: %+v", o)
	}
}

// --- Prices ---

func TestManualPriceIsKept(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	id := i.Offers[0].ID
	change := func(c OfferChange) Offer {
		t.Helper()
		i, err := w.ChangeOffer(t.Context(), id, c)
		if err != nil {
			t.Fatal(err)
		}
		return i.Offers[0]
	}
	if o := change(OfferChange{PriceDKK: Value[int64]{true, ptr[int64](30000)}}); !o.Manual || *o.PriceDKK != 30000 || *o.FoundPriceDKK != 35100 {
		t.Errorf("typed: %+v", o)
	}
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; *o.PriceDKK != 30000 || *o.FoundPriceDKK != 35100 {
		t.Errorf("refreshed: %+v", o)
	}
	if o := change(OfferChange{UseFoundPrice: ptr(false)}); o.FoundPriceDKK != nil || *o.PriceDKK != 30000 {
		t.Errorf("declined: %+v", o)
	}
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; o.FoundPriceDKK != nil {
		t.Errorf("asked again about the same price: %+v", o)
	}
	cheaper := card
	cheaper.Price = dkk(27900)
	w.proshop.put(cheaper)
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; o.FoundPriceDKK == nil || *o.FoundPriceDKK != 27900 {
		t.Errorf("not asked about a new price: %+v", o)
	}
	if o := change(OfferChange{UseFoundPrice: ptr(true)}); o.Manual || *o.PriceDKK != 27900 {
		t.Errorf("used: %+v", o)
	}
	change(OfferChange{PriceDKK: Value[int64]{true, ptr[int64](100)}, ShippingDKK: Value[int64]{true, ptr[int64](2500)}, Stock: ptr("out_of_stock")})
	o := change(OfferChange{Automatic: ptr(true)})
	if o.Manual || *o.PriceDKK != 27900 || *o.ShippingDKK != 2500 || o.Stock != shop.StockOut {
		t.Errorf("automatic: %+v", o)
	}
	if o = change(OfferChange{ShippingDKK: Value[int64]{Set: true}}); *o.ShippingDKK != 4500 {
		t.Errorf("shipping: %+v", o)
	}
	var points []int64
	for _, p := range w.item(i.ID).History[0].Points {
		points = append(points, p.PriceDKK)
	}
	if len(points) != 5 || points[0] != 35100 || points[1] != 30000 || points[2] != 27900 || points[3] != 100 || points[4] != 27900 {
		t.Errorf("history: %v", points)
	}
}

func TestFailedRefreshKeepsThePrice(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	i := w.add(cardLink)
	seen := w.now()
	w.proshop.fail(cardLink, &fetch.BackoffError{Host: "proshop.dk", Until: w.now().Add(time.Hour)})
	w.pass(47 * time.Hour)
	w.refreshAll()
	i = w.item(i.ID)
	o := at(t, i, "proshop")
	if *o.PriceDKK != 35100 || !o.PriceAt.Equal(seen) || o.Error == nil || o.Estimate {
		t.Errorf("after an hour of trouble: %+v", o)
	}
	if o := at(t, i, "computersalg"); o.Error != nil || !o.PriceAt.After(seen) {
		t.Errorf("the other shop was affected: %+v", o)
	}
	s, err := w.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range s.Shops {
		if v.ID == "proshop" && (v.RetryAt == nil || v.LastError == nil) {
			t.Errorf("shop: %+v", v)
		}
	}
	w.pass(2 * time.Hour)
	if o := at(t, w.item(i.ID), "proshop"); !o.Estimate || *o.PriceDKK != 35100 {
		t.Errorf("after 49 hours: %+v", o)
	}
	// The app tries again by itself.
	w.proshop.put(card)
	until(t, "Proshop is tried again", func() bool { return at(t, w.item(i.ID), "proshop").Error == nil })

	// A page that is gone cannot be bought from, and one without a price keeps the last.
	w.refreshed()
	w.proshop.fail(cardLink, shop.ErrNotFound)
	bare := cardElsewhere
	bare.Price = nil
	w.computersalg.put(bare)
	w.refreshAll()
	i = w.item(i.ID)
	if o := at(t, i, "proshop"); o.Stock != shop.StockOut || *o.PriceDKK != 35100 {
		t.Errorf("page gone: %+v", o)
	}
	if o := at(t, i, "computersalg"); *o.PriceDKK != 29200 || o.Error == nil {
		t.Errorf("price gone: %+v", o)
	}
}

func TestExchangeRates(t *testing.T) {
	w := newWorld(t)
	w.mu.Lock()
	w.rates = func() (currency.Rates, error) { return currency.Rates{}, errors.New("down") }
	w.mu.Unlock()
	w.stopApp()
	w.dir = t.TempDir() // without the rates that the first start fetched
	w.start()
	link := "https://eu.store.bambulab.com/products/hotend"
	w.bambu.put(shop.Product{URL: link, Name: "Hotend", Price: &shop.Money{Minor: 1000, Currency: "EUR"}, VATIncluded: true, Stock: shop.StockIn})
	i := w.add(link)
	o := i.Offers[0]
	if o.PriceDKK != nil || o.Original == nil || o.Error == nil || i.Status != statusNeedsPrice || len(i.History) != 0 {
		t.Fatalf("without rates: %s", describeItem(i))
	}
	w.mu.Lock()
	w.rates = func() (currency.Rates, error) { return goodRates, nil }
	w.mu.Unlock()
	w.pass(2 * time.Hour)
	until(t, "the rates arrive", func() bool { return w.item(i.ID).Best != nil })
	if o := w.item(i.ID).Offers[0]; *o.PriceDKK != 7460 {
		t.Errorf("with rates: %+v", o)
	}
	// Offline, the old rates stay in use, also after a restart.
	w.mu.Lock()
	w.rates = func() (currency.Rates, error) { return currency.Rates{}, errors.New("down") }
	w.mu.Unlock()
	w.pass(24 * time.Hour)
	w.restart()
	if o := w.item(i.ID).Offers[0]; o.PriceDKK == nil || *o.PriceDKK != 7460 {
		t.Errorf("offline: %+v", o)
	}
}

func TestVATIsExact(t *testing.T) {
	p := pricer{rates: goodRates}
	for _, c := range []struct {
		minor    int64
		currency string
		vat      bool
		want     int64
	}{
		{100, "DKK", true, 100}, {100, "DKK", false, 125}, {1, "DKK", false, 1}, {2, "DKK", false, 3}, {49843, "DKK", false, 62304},
		{1000, "EUR", true, 7460}, {1000, "EUR", false, 9326}, // 7460.4 and 9325.5
	} {
		if got, ok := p.dkk(shop.Money{Minor: c.minor, Currency: c.currency}, c.vat); !ok || got != c.want {
			t.Errorf("%+v: got %d %v", c, got, ok)
		}
	}
	if _, ok := p.dkk(shop.Money{Minor: 1, Currency: "XYZ"}, true); ok {
		t.Error("a currency without a rate was converted")
	}
	if c := p.clean(shop.Product{Price: dkk(maxPrice + 1), Shipping: dkk(-1)}); c.Price != nil || c.Shipping != nil {
		t.Errorf("absurd amounts are believed: %+v", c)
	}
}

// --- Refresh ---

func TestDailyRefresh(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.add(cardLink)
	w.pass(30 * time.Minute)
	time.Sleep(30 * time.Millisecond)
	if n := w.proshop.readCount(cardLink); n != 1 {
		t.Fatalf("%d reads before the night", n)
	}

	// The server was off for days: it catches up once.
	w.stopApp()
	w.pass(72 * time.Hour)
	w.start()
	until(t, "it catches up", func() bool { return w.Refreshing().LastAt != nil && !w.Refreshing().Running })
	time.Sleep(30 * time.Millisecond)
	if n := w.proshop.readCount(cardLink); n != 2 {
		t.Errorf("%d reads after catching up", n)
	}
	for day := range 3 {
		before := w.proshop.readCount(cardLink)
		w.pass(24 * time.Hour)
		until(t, "the daily refresh", func() bool { return w.proshop.readCount(cardLink) > before })
		w.refreshed()
		time.Sleep(20 * time.Millisecond)
		if n := w.proshop.readCount(cardLink); n != before+1 {
			t.Errorf("day %d: %d reads", day, n-before)
		}
	}

	// Bought items are left alone.
	p := w.plan()
	if _, err := w.Buy(t.Context(), asOrder(p, p.Orders[0])); err != nil {
		t.Fatal(err)
	}
	before := w.proshop.readCount(cardLink)
	w.refreshAll()
	if n := w.proshop.readCount(cardLink); n != before {
		t.Error("a bought item was refreshed")
	}
}

func TestNightIsLocalAndRandom(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Copenhagen")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC) // already the 26th in Denmark
	a := New(Options{Location: zone, Now: func() time.Time { return now }})
	defer a.Close()
	different := map[time.Time]bool{}
	for range 100 {
		n := a.nextNight()
		if h := n.Hour(); n.Day() != 27 || h < nightStarts || h >= nightStarts+nightHours {
			t.Fatalf("at %v", n)
		}
		different[n] = true
	}
	if len(different) < 50 {
		t.Error("the time is not random")
	}
}

func TestBlockedPagesAreLeftAlone(t *testing.T) {
	w := newWorld(t)
	link := "https://blocked.dk/1"
	w.any.fail(link, shop.ErrBlocked)
	i, _, err := w.Add(t.Context(), NewItem{Name: "Thing", URL: link, ShopName: "Blocked", PriceDKK: ptr[int64](100)})
	if err != nil {
		t.Fatal(err)
	}
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; o.Error == nil || *o.PriceDKK != 100 || w.any.readCount(link) != 1 {
		t.Fatalf("%d reads: %+v", w.any.readCount(link), o)
	}
	for range 3 {
		last := *w.Refreshing().LastAt
		w.pass(24 * time.Hour)
		until(t, "the daily refresh", func() bool { return w.Refreshing().LastAt.After(last) })
	}
	if n := w.any.readCount(link); n != 1 {
		t.Errorf("the shop was asked %d times", n)
	}
	w.refreshAll()
	if n := w.any.readCount(link); n != 2 {
		t.Errorf("when Marc asks: %d", n)
	}
}

func TestItemRefresh(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	cheaper := card
	cheaper.Price = dkk(100)
	w.proshop.put(cheaper)
	w.pass(time.Minute)
	if _, err := w.RefreshItem(t.Context(), i.ID); err != nil {
		t.Fatal(err)
	}
	w.refreshed()
	if o := w.item(i.ID).Offers[0]; *o.PriceDKK != 100 || w.Refreshing().LastAt != nil {
		t.Errorf("%+v %+v", o, w.Refreshing())
	}
	if _, err := w.RefreshItem(t.Context(), 999); code(err) != CodeNotFound {
		t.Error(err)
	}
}

// --- Restarts ---

func TestSearchContinuesAfterRestart(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	w.computersalg.gate = make(chan struct{})
	i, _, err := w.Add(t.Context(), NewItem{URL: cardLink})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "Computersalg is searching", func() bool { return len(w.computersalg.queries()) == 1 })
	w.stopApp()
	close(w.computersalg.gate)
	w.start()
	if i = w.settled(i.ID); i.OfferCount != 2 {
		t.Error(describeItem(i))
	}
}

func TestRefreshContinuesAfterRestart(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	w.pass(time.Minute)
	err := w.Store.Update(t.Context(), func(tx *store.Tx) error { return setTimeSetting(tx, refreshStartedKey, w.now()) })
	if err != nil {
		t.Fatal(err)
	}
	w.restart()
	w.refreshed()
	if n := w.proshop.readCount(cardLink); n != 2 {
		t.Errorf("%d reads", n)
	}
	if o := w.item(i.ID).Offers[0]; !o.CheckedAt.Equal(w.now()) {
		t.Errorf("checked at %v", o.CheckedAt)
	}
}

func TestCloseLeavesNothingRunning(t *testing.T) {
	before := runtime.NumGoroutine()
	t.Run("run", func(t *testing.T) {
		w := newWorld(t)
		w.proshop.put(card)
		w.computersalg.gate = make(chan struct{}) // never opens
		if _, _, err := w.Add(t.Context(), NewItem{URL: cardLink}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.RefreshAll(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	until(t, "the goroutines end", func() bool { return runtime.NumGoroutine() <= before })
}

// --- Buying ---

func TestBuyAndUndo(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	i := w.add(cardLink)
	if _, err := w.ChangeItem(t.Context(), i.ID, ItemChange{Quantity: ptr[int64](2), Notes: ptr("one for the car")}); err != nil {
		t.Fatal(err)
	}
	p := w.plan()
	if len(p.Orders) != 1 || p.Orders[0].ShippingDKK != 0 || p.TotalDKK != 58400 {
		t.Fatalf("plan: %+v", p)
	}
	order := asOrder(p, p.Orders[0])

	// A double click is one purchase.
	var wg sync.WaitGroup
	var bought [4]Purchase
	for n := range bought {
		wg.Go(func() {
			var err error
			if bought[n], err = w.Buy(t.Context(), order); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	history, err := w.Purchases(t.Context())
	if err != nil || len(history) != 1 {
		t.Fatalf("%d purchases, %v", len(history), err)
	}
	for _, b := range bought {
		if b.ID != history[0].ID || b.TotalDKK != 58400 || b.Lines[0].Quantity != 2 || b.Lines[0].UnitDKK != 29200 || !b.CanUndo {
			t.Errorf("bought %+v", b)
		}
	}
	if _, err := w.Item(t.Context(), i.ID); code(err) != CodeNotFound {
		t.Errorf("still on the list: %v", err)
	}
	if err := w.DeleteItem(t.Context(), i.ID); code(err) != CodeNotFound {
		t.Errorf("a bought item could be deleted: %v", err)
	}

	w.restart()
	if err := w.UndoPurchase(t.Context(), history[0].ID); err != nil {
		t.Fatal(err)
	}
	if j := w.item(i.ID); j.Quantity != 2 || j.Notes != "one for the car" || j.OfferCount != 2 {
		t.Errorf("came back as %s", describeItem(j))
	}
	if err := w.UndoPurchase(t.Context(), history[0].ID); code(err) != CodeNotFound {
		t.Errorf("undoing twice: %v", err)
	}
	if history, _ := w.Purchases(t.Context()); len(history) != 0 {
		t.Errorf("history: %+v", history)
	}
}

func TestBuyChecksTheOrder(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	i := w.add(cardLink)
	other, _, err := w.Add(t.Context(), NewItem{Name: "Something", ShopID: "proshop"})
	if err != nil {
		t.Fatal(err)
	}
	pro := OrderLine{i.ID, at(t, i, "proshop").ID, 1, 35100}
	cs := OrderLine{i.ID, at(t, i, "computersalg").ID, 1, 29200}
	for name, c := range map[string]struct {
		order Order
		want  string
	}{
		"nothing":            {Order{"proshop", store.Personal, shop.GroupCompare, nil, 0}, CodeInvalid},
		"an unknown shop":    {Order{"nowhere", store.Personal, shop.GroupCompare, []OrderLine{pro}, 4500}, CodeNotFound},
		"another shop":       {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{cs}, 4500}, CodeConflict},
		"another buyer":      {Order{"proshop", store.Company, shop.GroupCompare, []OrderLine{pro}, 4500}, CodeConflict},
		"no buyer":           {Order{"proshop", "", shop.GroupCompare, []OrderLine{pro}, 4500}, CodeConflict},
		"another group":      {Order{"proshop", store.Personal, shop.GroupBambuLab, []OrderLine{pro}, 4500}, CodeConflict},
		"another item":       {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{{other.ID, pro.OfferID, 1, 35100}}, 4500}, CodeConflict},
		"twice":              {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{pro, pro}, 4500}, CodeInvalid},
		"an item that's not": {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{pro, {999, pro.OfferID, 1, 35100}}, 4500}, CodeConflict},
		"without a price":    {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{pro, {other.ID, other.Offers[0].ID, 1, 0}}, 4500}, CodeConflict},
		"another quantity":   {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{{i.ID, pro.OfferID, 2, 35100}}, 4500}, CodeConflict},
		"another price":      {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{{i.ID, pro.OfferID, 1, 35000}}, 4500}, CodeConflict},
		"other shipping":     {Order{"proshop", store.Personal, shop.GroupCompare, []OrderLine{pro}, 0}, CodeConflict},
	} {
		if _, err := w.Buy(t.Context(), c.order); code(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if items, _ := w.Items(t.Context()); len(items) != 2 {
		t.Errorf("a refused order took items off the list: %d left", len(items))
	}
}

// --- Plan ---

func TestPlan(t *testing.T) {
	w := newWorld(t)
	hand := func(name, priority string, prices map[string]int64) int64 {
		t.Helper()
		i, _, err := w.Add(t.Context(), NewItem{Name: name, Priority: &priority})
		if err != nil {
			t.Fatal(err)
		}
		for id, p := range prices {
			if _, err := w.AddOffer(t.Context(), i.ID, NewOffer{ShopID: id, PriceDKK: &p}); err != nil {
				t.Fatal(err)
			}
		}
		w.settled(i.ID)
		return i.ID
	}
	hand("Card", Now, map[string]int64{"computersalg": 29200, "power": 32900})
	plug := hand("Plug", Now, map[string]int64{"computersalg": 13900, "power": 12900})
	later := hand("Cable", Later, map[string]int64{"computersalg": 5000})
	none := hand("Wish", Now, nil)

	p := w.plan()
	// Together they reach free shipping at Computersalg, though the plug costs more.
	if p.TotalDKK != 43100 || len(p.Orders) != 1 || p.Orders[0].ShopName != "Computersalg" || p.Orders[0].ShippingSource != "rule" || p.Estimate {
		t.Errorf("plan: %+v", p)
	}
	if r := p.Orders[0].FreeShippingRemainingDKK; r == nil || *r != 0 {
		t.Errorf("until free shipping: %v", value(r))
	}
	if len(p.Comparisons) == 0 || p.Comparisons[0].Kind != "single_shop" && p.Comparisons[0].Kind != "cheapest_per_item" {
		t.Errorf("comparisons: %+v", p.Comparisons)
	}
	if len(p.Tips) != 1 || p.Tips[0].ItemID != later || p.Tips[0].SavingDKK != 4900 || p.Tips[0].ExtraDKK != 5000 {
		t.Errorf("tips: %+v", p.Tips)
	}
	if len(p.Unavailable) != 1 || p.Unavailable[0].ItemID != none || p.Unavailable[0].Reason != "no_price" {
		t.Errorf("unavailable: %+v", p.Unavailable)
	}

	// Marc's own rule goes before the shop's.
	s, err := w.SetShipping(t.Context(), "computersalg", ptr[int64](10000), nil)
	if err != nil || *s.ShippingRuleSource != "user" {
		t.Fatal(s, err)
	}
	if p := w.plan(); p.TotalDKK != 45800+5000 || p.Orders[0].ShopID != "power" || p.Orders[0].ShippingSource != "default" || !p.Orders[0].ShippingEstimate || !p.Orders[0].Estimate {
		t.Errorf("with Marc's rule: %+v", p)
	}
	if s, err = w.SetShipping(t.Context(), "computersalg", nil, nil); err != nil || *s.ShippingRuleSource != "shop" || *s.ShippingFeeDKK != 4900 {
		t.Error(s, err)
	}
	if _, err := w.SetShipping(t.Context(), "computersalg", nil, ptr[int64](1)); code(err) != CodeInvalid {
		t.Error(err)
	}
	if _, err := w.SetShipping(t.Context(), "nowhere", ptr[int64](1), nil); code(err) != CodeNotFound {
		t.Error(err)
	}
	if err := w.DeleteItem(t.Context(), plug); err != nil {
		t.Fatal(err)
	}
	if p := w.plan(); p.TotalDKK != 29200+4900 {
		t.Errorf("without the plug: %+v", p)
	}
}

func TestPlanMarksEstimatedShipping(t *testing.T) {
	w := newWorld(t)
	stated := card
	stated.Shipping = dkk(3900)
	w.proshop.put(stated)
	w.add(cardLink)
	if o := w.plan().Orders[0]; o.ShippingSource != "page" || o.ShippingDKK != 3900 || o.ShippingEstimate {
		t.Errorf("just read: %+v", o)
	}

	// Nobody has confirmed the shop's own rule until Marc sets one.
	if _, _, err := w.Add(t.Context(), NewItem{Name: "PLA", ShopID: "bambulab", PriceDKK: ptr[int64](15000)}); err != nil {
		t.Fatal(err)
	}
	bambu := func() PlanOrder {
		t.Helper()
		p, err := w.Plan(t.Context())
		if err != nil || len(p.Groups) != 2 {
			t.Fatal(p, err)
		}
		return p.Groups[1].Orders[0]
	}
	if o := bambu(); o.ShippingSource != "rule" || !o.ShippingEstimate || !o.Estimate {
		t.Errorf("the shop's rule: %+v", o)
	}
	if _, err := w.SetShipping(t.Context(), "bambulab", ptr[int64](7500), nil); err != nil {
		t.Fatal(err)
	}
	if o := bambu(); o.ShippingDKK != 7500 || o.ShippingEstimate {
		t.Errorf("Marc's rule: %+v", o)
	}

	// What the page said more than 48 hours ago may have changed.
	w.proshop.fail(cardLink, shop.ErrBlocked)
	w.pass(49 * time.Hour)
	if o := w.plan().Orders[0]; o.ShippingDKK != 3900 || !o.ShippingEstimate {
		t.Errorf("read long ago: %+v", o)
	}
}

// --- Offers by link ---

func TestAddOffer(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	// Another listing at the same shop, which looks like another product.
	other := shop.Product{URL: "https://www.proshop.dk/x/9", Name: "Hukommelseskort", Price: dkk(20000), VATIncluded: true, Stock: shop.StockIn}
	w.proshop.put(other)
	i, err := w.AddOffer(t.Context(), i.ID, NewOffer{URL: other.URL})
	if err != nil || i.OfferCount != 2 || i.Best.PriceDKK != 20000 {
		t.Fatal(describeItem(i), err)
	}
	if n := len(i.History); n != 1 || len(i.History[0].Points) != 2 || i.History[0].Points[1].PriceDKK != 20000 {
		t.Errorf("history: %+v", i.History)
	}
	variants := other
	variants.URL, variants.Price, variants.Variants = "https://www.proshop.dk/x/10", nil, []shop.Variant{{ID: "1", Name: "A"}, {ID: "2", Name: "B"}}
	w.proshop.put(variants)
	for name, n := range map[string]NewOffer{
		"nothing":       {},
		"no price":      {ShopName: "Shop"},
		"many variants": {URL: variants.URL},
		"a bad stock":   {ShopName: "Shop", PriceDKK: ptr[int64](1), Stock: ptr("some")},
	} {
		if _, err := w.AddOffer(t.Context(), i.ID, n); code(err) != CodeInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.AddOffer(t.Context(), 999, NewOffer{URL: other.URL}); code(err) != CodeNotFound {
		t.Error(err)
	}
	// Typing a price for the same shop and link again changes the offer.
	for _, price := range []int64{500, 400} {
		if i, err = w.AddOffer(t.Context(), i.ID, NewOffer{ShopName: "Corner shop", URL: "https://corner.dk/1", PriceDKK: &price}); err != nil {
			t.Fatal(err)
		}
	}
	if i.OfferCount != 3 || i.Best.PriceDKK != 400 {
		t.Error(describeItem(i))
	}
}

// --- Pictures ---

func TestPictures(t *testing.T) {
	w := newWorld(t)
	jpeg := append([]byte("\xff\xd8\xff\xe0"), make([]byte, 100)...)
	w.mu.Lock()
	w.pictures["https://img.example/a.jpg"] = jpeg
	w.pictures["https://img.example/b.svg"] = []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	w.mu.Unlock()
	good, bad := card, cardElsewhere
	good.Image, bad.Image, bad.EAN = "https://img.example/a.jpg", "https://img.example/b.svg", ""
	w.proshop.put(good)
	i := w.add(cardLink)
	id, _ := idOf(*i.ImageURL)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if kind, data, err := w.Image(t.Context(), id); err != nil || kind != "image/jpeg" || len(data) != len(jpeg) {
				t.Errorf("%s, %d bytes, %v", kind, len(data), err)
			}
		})
	}
	wg.Wait()
	w.mu.Lock()
	n := w.fetched["https://img.example/a.jpg"]
	w.mu.Unlock()
	if n != 1 {
		t.Errorf("downloaded %d times", n)
	}

	bad.Name = "Something else entirely"
	w.computersalg.put(bad)
	j := w.add(bad.URL)
	until(t, "the bad picture is dropped", func() bool { return w.item(j.ID).ImageURL == nil })
	if _, _, err := w.Image(t.Context(), 999); code(err) != CodeNotFound {
		t.Error(err)
	}
}

func idOf(link string) (id int64, err error) {
	u, err := url.Parse(link)
	if err != nil {
		return 0, err
	}
	return unid(strings.TrimPrefix(u.Path, imagePath)), nil
}

func TestPictureType(t *testing.T) {
	avif := "\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1miaf"
	for body, want := range map[string]string{
		"\xff\xd8\xff\xe0abc": "image/jpeg", "\x89PNG\r\n\x1a\nabc": "image/png", "GIF89a...": "image/gif",
		"RIFF\x00\x00\x00\x00WEBPVP8 ": "image/webp", avif: "image/avif",
		"<svg></svg>": "", "<?xml version='1.0'?><svg/>": "", "<html>": "", "": "", "\x00\x00\x00\x1cftypmp42\x00\x00\x00\x00isommp42mp41": "",
		"\xff\xff\xff\xffftypavif": "",
	} {
		if got := pictureType([]byte(body)); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}
