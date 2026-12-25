package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

func has(i Item, shopID string) bool {
	for _, o := range i.Offers {
		if o.ShopID == shopID {
			return true
		}
	}
	return false
}

var kingston = shop.Product{Name: "Kingston Canvas Go 32 GB", Brand: "Kingston", MPN: "SDCG3/32GB", EAN: "0740617301168", Price: dkk(4900), VATIncluded: true, Stock: shop.StockIn}

func TestPageThatBecomesAnotherProduct(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	i := w.add(cardLink)

	// Shopcom found this one itself, so it looks for the product again.
	other := kingston
	other.URL = cardElsewhere.URL
	w.computersalg.put(other)
	w.refreshAll()
	if i = w.settled(i.ID); has(i, "computersalg") || searched(i)["computersalg"] != store.None {
		t.Errorf("found by a search: %s", describeItem(i))
	}
	if p := w.plan(); p.Orders[0].ShopID != "proshop" || p.TotalDKK != 35100+4500 {
		t.Errorf("plan: %+v", p)
	}

	// Marc chose this one, so he has to look.
	other.URL = cardLink
	w.proshop.put(other)
	for range 2 {
		w.refreshAll()
		o := at(t, w.item(i.ID), "proshop")
		if *o.PriceDKK != 35100 || o.Name != card.Name || o.Stock != shop.StockOut || o.Error == nil || !strings.Contains(*o.Error, "Kingston") {
			t.Fatalf("chosen by Marc: %+v", o)
		}
	}
	if p := w.plan(); len(p.Orders) != 0 {
		t.Errorf("plan: %+v", p)
	}
	w.proshop.put(card)
	w.refreshAll()
	if o := at(t, w.item(i.ID), "proshop"); o.Error != nil || o.Stock != shop.StockIn {
		t.Errorf("the page is right again: %+v", o)
	}

	// Adding the link again means that it is right.
	w.proshop.put(other)
	w.refreshAll()
	i, err := w.AddOffer(t.Context(), i.ID, NewOffer{URL: cardLink})
	if err != nil {
		t.Fatal(err)
	}
	if o := at(t, i, "proshop"); *o.PriceDKK != 4900 || o.Error != nil || o.Name != kingston.Name {
		t.Errorf("added again: %+v", o)
	}
}

func TestOtherProduct(t *testing.T) {
	was := store.Offer{Name: "SanDisk Ultra 128 GB", Brand: "SanDisk", MPN: "SDSQUA4-128G", EAN: "0619659173104", PriceAt: time.Now()}
	bare := store.Offer{Name: "USB cable 2 m black", PriceAt: time.Now()}
	red := store.Offer{Name: "Shirt", Variant: "Red / 1 kg", VariantID: "r", MPN: "S-100-R", PriceAt: time.Now()}
	for name, c := range map[string]struct {
		o    store.Offer
		p    shop.Product
		want bool
	}{
		"the same":                     {was, shop.Product{Name: was.Name, Brand: "SanDisk", MPN: was.MPN, EAN: was.EAN}, false},
		"another name":                 {was, shop.Product{Name: "Hukommelseskort", EAN: was.EAN}, false},
		"another barcode for the part": {was, shop.Product{Name: was.Name, Brand: "SanDisk", MPN: was.MPN, EAN: "0740617301168"}, false},
		"a corrected part number":      {was, shop.Product{Name: was.Name, Brand: "SanDisk", MPN: "SDSQUA4-128G-GN6MA"}, false},
		"another brand":                {was, kingston, true},
		"another size":                 {was, shop.Product{Name: "SanDisk Ultra 64 GB", Brand: "SanDisk"}, true},
		"another colour":               {bare, shop.Product{Name: "USB cable 2 m white"}, true},
		"something else entirely":      {bare, shop.Product{Name: "Garden chair"}, true},
		"the variant spelled anew":     {red, shop.Product{Name: "Shirt", Variant: "red/1kg"}, false},
		"another variant":              {red, shop.Product{Name: "Shirt", Variant: "Blue / 1 kg"}, true},
		"no variant any more":          {red, shop.Product{Name: "Shirt"}, true},
		"the variant in the name":      {red, shop.Product{Name: "Shirt Red / 1 kg"}, false},
		"the variant's part number":    {red, shop.Product{Name: "Shirt", MPN: "S-100-R"}, false},
		"never read before":            {store.Offer{Name: "Card"}, kingston, false},
	} {
		if got := otherProduct(c.o, c.p); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestCorrectedCodeDropsWhatTheWrongOneFound(t *testing.T) {
	w := newWorld(t)
	old := shop.Product{URL: "https://www.computersalg.dk/i/1/a", Name: "Seagate IronWolf 8TB old", Brand: "Seagate", MPN: "ST8000VN0022",
		EAN: "7636490076534", Price: dkk(100000), VATIncluded: true, Stock: shop.StockIn}
	right := shop.Product{URL: "https://www.computersalg.dk/i/2/b", Name: "Seagate IronWolf 8TB", Brand: "Seagate", MPN: "ST8000VN002",
		EAN: "8719706020282", Price: dkk(284300), VATIncluded: true, Stock: shop.StockIn}
	w.computersalg.put(old)
	w.computersalg.put(right)
	for name, c := range map[string]struct {
		wrong NewItem
		fix   ItemChange
	}{
		"the part number": {NewItem{Name: "IronWolf 8TB", Brand: "Seagate", MPN: old.MPN}, ItemChange{MPN: &right.MPN}},
		"the barcode":     {NewItem{Name: "IronWolf 8TB", EAN: old.EAN}, ItemChange{EAN: &right.EAN}},
	} {
		t.Run(name, func(t *testing.T) {
			i, _, err := w.Add(t.Context(), c.wrong)
			if err != nil {
				t.Fatal(err)
			}
			if i = w.settled(i.ID); i.OfferCount != 1 || i.EAN == nil || i.MPN == nil {
				t.Fatal(describeItem(i))
			}
			if _, err := w.ChangeItem(t.Context(), i.ID, c.fix); err != nil {
				t.Fatal(err)
			}
			i = w.settled(i.ID)
			if i.OfferCount != 1 || i.Best.PriceDKK != 284300 || *i.EAN != right.EAN || *i.MPN != right.MPN {
				t.Error(describeItem(i))
			}
			if err := w.DeleteItem(t.Context(), i.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRejectingTheSourceOfACode(t *testing.T) {
	for name, reject := range map[string]func(*world, int64) (Item, error){
		"rejected": func(w *world, id int64) (Item, error) {
			return w.ChangeOffer(w.t.Context(), id, OfferChange{State: ptr(store.Rejected)})
		},
		"deleted": func(w *world, id int64) (Item, error) { return w.DeleteOffer(w.t.Context(), id) },
		"taken back": func(w *world, id int64) (Item, error) {
			return w.ChangeOffer(w.t.Context(), id, OfferChange{State: ptr(store.Suggested)})
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			i, o := suggestion(w)
			// The barcode of the suggestion leads to this one, which would then confirm it.
			w.computersalg.put(shop.Product{URL: "https://www.computersalg.dk/i/3/x", Name: "Hama ladekabel", MPN: "A80E2G11", Brand: "Anker",
				EAN: "194644098537", Price: dkk(1900), VATIncluded: true, Stock: shop.StockIn})
			w.change(o.ID, OfferChange{State: ptr(store.Accepted)})
			until(t, "the barcode finds another", func() bool { return w.item(i.ID).OfferCount == 3 })
			w.settled(i.ID)
			i, err := reject(w, o.ID)
			if err != nil {
				t.Fatal(err)
			}
			i = w.settled(i.ID)
			if i.EAN != nil || i.MPN != nil || i.OfferCount != 1 || *i.Brand != "Anker" {
				t.Error(describeItem(i))
			}
			if p := w.plan(); p.Orders[0].ShopID != "proshop" {
				t.Errorf("plan: %+v", p)
			}
		})
	}
}

func TestLearnedBrandIsForgottenToo(t *testing.T) {
	w := newWorld(t)
	w.power.finds(shop.Product{URL: "https://www.power.dk/p-9/", Name: "USB-C kabel 1.8 m sort", Brand: "Hama", MPN: "HX00201111", Price: dkk(100), VATIncluded: true})
	i, _, err := w.Add(t.Context(), NewItem{Name: "USB-C kabel 1.8 m sort"})
	if err != nil {
		t.Fatal(err)
	}
	o := at(t, w.settled(i.ID), "power")
	w.change(o.ID, OfferChange{State: ptr(store.Accepted)})
	if i = w.settled(i.ID); i.Brand == nil || *i.Brand != "Hama" {
		t.Fatal(describeItem(i))
	}
	if i = w.change(o.ID, OfferChange{State: ptr(store.Rejected)}); i.Brand != nil || i.MPN != nil {
		t.Errorf("brand %v in %s", value(i.Brand), describeItem(i))
	}
}

func TestRefreshLearnsABarcode(t *testing.T) {
	w := newWorld(t)
	link := "https://www.proshop.dk/x/5"
	mouse := shop.Product{URL: link, Name: "Mouse", Price: dkk(100), VATIncluded: true}
	w.proshop.put(mouse)
	w.power.put(shop.Product{URL: "https://www.power.dk/p-1/", Name: "Trådløs mus", EAN: "5099206103726", Price: dkk(69), VATIncluded: true})
	i := w.add(link)
	mouse.EAN = "5099206103726"
	w.proshop.put(mouse)
	w.refreshAll()
	until(t, "Power is asked for the barcode", func() bool { return has(w.item(i.ID), "power") })
	if i = w.settled(i.ID); i.EAN == nil || at(t, i, "power").State != store.Accepted {
		t.Error(describeItem(i))
	}
}

func TestRefreshSettlesASuggestion(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	unsure := cardElsewhere
	unsure.EAN = ""
	w.computersalg.finds(unsure)
	i := w.add(cardLink)
	if at(t, i, "computersalg").State != store.Suggested {
		t.Fatal(describeItem(i))
	}
	w.computersalg.put(cardElsewhere)
	w.refreshAll()
	if o := at(t, w.item(i.ID), "computersalg"); o.State != store.Accepted {
		t.Errorf("the page has the barcode now: %s", describeItem(w.item(i.ID)))
	}
	// A code that a shop made up does not replace a real one.
	made := cardElsewhere
	made.EAN = "2000000381237"
	w.computersalg.put(made)
	w.refreshAll()
	if o := at(t, w.item(i.ID), "computersalg"); *o.EAN != cardElsewhere.EAN || o.State != store.Accepted {
		t.Errorf("a made-up barcode: %s", describeItem(w.item(i.ID)))
	}
}

func TestDelistedProductKeepsItsName(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	w.proshop.put(shop.Product{URL: cardLink, Name: "sandisk high endurance microsd"})
	w.proshop.fail(cardLink, shop.ErrNotFound)
	w.refreshAll()
	check := func(when string) {
		t.Helper()
		if o := at(t, w.item(i.ID), "proshop"); o.Name != card.Name || o.Stock != shop.StockOut || *o.PriceDKK != 35100 || o.Error == nil {
			t.Errorf("%s: %+v", when, o)
		}
	}
	check("refreshed")
	if _, err := w.AddOffer(t.Context(), i.ID, NewOffer{URL: cardLink}); err != nil {
		t.Fatal(err)
	}
	check("added again")
}

func TestRefusedKey(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	w.farnell.results = func(shop.Query) ([]shop.Product, error) { return nil, shop.ErrKeyRefused }
	if err := w.SetKey(t.Context(), "farnell", "wrong-key-123"); err != nil {
		t.Fatal(err)
	}
	if i = w.settled(i.ID); searched(i)["farnell"] != store.Failed {
		t.Error(describeItem(i))
	}
	lastError := func() any {
		t.Helper()
		s, err := w.Settings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range s.Shops {
			if v.ID == "farnell" {
				return value(v.LastError)
			}
		}
		return nil
	}
	if e, _ := lastError().(string); !strings.Contains(e, "refused the API key") {
		t.Errorf("last error: %q", e)
	}
	if err := w.SetKey(t.Context(), "farnell", ""); err != nil {
		t.Fatal(err)
	}
	if e := lastError(); e != nil {
		t.Errorf("without the key: %v", e)
	}
}

func TestOnlyShopsOfTheSameGroup(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	w.ali.put(shop.Product{URL: cameraLink, Name: "card", Price: dkk(100), VATIncluded: true, Stock: shop.StockIn})
	for name, n := range map[string]NewOffer{
		"a link":    {URL: cameraLink},
		"by hand":   {ShopID: "bambulab", PriceDKK: ptr[int64](100)},
		"with both": {URL: cameraLink, PriceDKK: ptr[int64](100)},
	} {
		if _, err := w.AddOffer(t.Context(), i.ID, n); code(err) != CodeInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	if i = w.item(i.ID); i.OfferCount != 1 {
		t.Error(describeItem(i))
	}
}

func TestTheSameOfferTypedTwice(t *testing.T) {
	w := newWorld(t)
	i, _, err := w.Add(t.Context(), NewItem{Name: "Glue"})
	if err != nil {
		t.Fatal(err)
	}
	for _, price := range []int64{100, 100, 90} {
		if i, err = w.AddOffer(t.Context(), i.ID, NewOffer{ShopName: "Corner shop", PriceDKK: &price}); err != nil {
			t.Fatal(err)
		}
	}
	if i.OfferCount != 1 || i.Best.PriceDKK != 90 {
		t.Error(describeItem(i))
	}
	_, err = w.AddOffer(t.Context(), i.ID, NewOffer{ShopName: "Corner shop", PriceDKK: ptr[int64](maxPrice + 1)})
	if err == nil || !strings.Contains(err.Error(), "10.000.000 kr.") {
		t.Errorf("too much: %v", err)
	}
}

func TestRetrySurvivesARestart(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	w.proshop.fail(cardLink, shop.ErrNotProduct)
	w.proshop.fail(cardLink, errDown)
	w.refreshAll()
	reading := make(chan struct{})
	w.proshop.hold(cardLink, reading)
	w.pass(retryAfter + time.Minute)
	<-reading // the retry has begun, and is cut off
	w.stopApp()
	w.proshop.hold(cardLink, nil)
	w.proshop.put(card)
	w.start()
	until(t, "the retry", func() bool { return at(t, w.item(i.ID), "proshop").Error == nil })
}
