package app

import (
	"errors"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

var errDown = errors.New("connection refused")

const (
	rollLink  = "https://eu.store.bambulab.com/products/pla-basic"
	cableLink = "https://shop.example/cable"
)

var (
	rolls = shop.Product{URL: rollLink, Name: "PLA Basic", Brand: "Bambu Lab", VATIncluded: true, VATConverted: true, Variants: []shop.Variant{
		{ID: "1", Name: "Black", URL: rollLink + "?id=1", Price: eur(2100), Listed: eur(1999), Stock: shop.StockIn,
			QuantityPrices: []shop.QuantityPrice{{From: 4, Price: *eur(1500)}}},
		{ID: "2", Name: "White", URL: rollLink + "?id=2", Price: eur(5000), Listed: eur(4760), Stock: shop.StockOut,
			QuantityPrices: []shop.QuantityPrice{{From: 4, Price: *eur(3000)}}},
	}}
	cables = shop.Product{URL: cableLink, ShopID: "web:shop.example", Name: "Anker 543 USB-C kabel", Brand: "Anker", MPN: "A8054", VATIncluded: true,
		Variants: []shop.Variant{
			{ID: "b", Name: "Sort", URL: cableLink + "#variant=b", MPN: "A8054", Price: dkk(12000), Stock: shop.StockIn},
			{ID: "w", Name: "Hvid", URL: cableLink + "#variant=w", MPN: "A8054", Price: dkk(13000), Stock: shop.StockIn},
		}}
)

// roll is the page of one variant.
func roll(n int) shop.Product {
	v := rolls.Variants[n]
	return shop.Product{URL: v.URL, Name: rolls.Name, Brand: rolls.Brand, Variant: v.Name, Price: v.Price, Listed: v.Listed,
		QuantityPrices: v.QuantityPrices, VATIncluded: true, VATConverted: true, Stock: v.Stock}
}

func TestVariantChosenWhileThePageIsRead(t *testing.T) {
	w := newWorld(t)
	w.bambu.put(rolls)
	w.bambu.put(roll(0))
	w.bambu.put(roll(1))
	i := w.add(rollLink)
	w.choose(i.ID, "1")
	w.pass(time.Minute)
	reading := make(chan struct{})
	w.bambu.hold(roll(0).URL, reading)
	if _, err := w.RefreshItem(t.Context(), i.ID); err != nil {
		t.Fatal(err)
	}
	<-reading
	w.choose(i.ID, "2")
	reading <- struct{}{}
	w.refreshed()
	o := w.item(i.ID).Offers[0]
	if *o.Variant != "White" || o.URL != roll(1).URL || *o.PriceDKK != 37302 || o.Stock != shop.StockOut || !o.CheckedAt.Equal(w.now()) {
		t.Errorf("%+v", o)
	}
}

func TestOtherVariantOnTheChosenLink(t *testing.T) {
	w := newWorld(t)
	white, black := roll(1), roll(0)
	w.bambu.put(white)
	i := w.add(white.URL)
	if i.Variant == nil || *i.Variant != "White" {
		t.Errorf("variant %v", value(i.Variant))
	}
	black.URL = white.URL
	w.bambu.put(black)
	w.refreshAll()
	if o := w.item(i.ID).Offers[0]; *o.PriceDKK != 37302 || o.Stock != shop.StockOut || o.Error == nil {
		t.Errorf("%+v", o)
	}
}

func TestAnotherVariantIsAnotherProduct(t *testing.T) {
	w := newWorld(t)
	w.any.put(cables)
	black := shop.Product{URL: "https://www.power.dk/p-2/", Name: "Anker 543 USB-C kabel sort", Brand: "Anker", EAN: "5099206103726", Price: dkk(5900), VATIncluded: true, Stock: shop.StockIn}
	noted := black
	noted.URL, noted.Name = "https://www.proshop.dk/x/7", "Anker 543 USB-C sort kabel"
	w.power.finds(black)
	w.proshop.put(noted)

	i := w.add(cableLink)
	i = w.choose(i.ID, "b")
	if i.Variant == nil || *i.Variant != "Sort" || i.Name != cables.Name {
		t.Errorf("chosen: %v, %s", value(i.Variant), describeItem(i))
	}
	w.change(at(t, i, "power").ID, OfferChange{State: ptr(store.Accepted)})
	if _, err := w.AddOffer(t.Context(), i.ID, NewOffer{URL: noted.URL}); err != nil {
		t.Fatal(err)
	}
	w.change(at(t, w.settled(i.ID), "web:shop.example").ID, OfferChange{ShippingDKK: Value[int64]{true, ptr[int64](100)}})

	// None of what Marc said about the black one holds for the white one.
	i = w.choose(i.ID, "w")
	if has(i, "power") {
		t.Error("the black one at Power is still there: " + describeItem(i))
	}
	if o := at(t, i, "proshop"); o.State != store.Suggested {
		t.Errorf("the black one that Marc added: %+v", o)
	}
	if o := at(t, i, "web:shop.example"); *o.PriceDKK != 13000 || o.ShippingDKK != nil || o.State != store.Accepted {
		t.Errorf("the white one: %+v", o)
	}
	if p := w.plan(); len(p.Orders) != 1 || p.Orders[0].Lines[0].URL != cableLink+"#variant=w" || *p.Orders[0].Lines[0].Variant != "Hvid" {
		t.Errorf("plan: %+v", p)
	}
}

func TestPartNumberForAllColours(t *testing.T) {
	w := newWorld(t)
	w.any.put(cables)
	found := func(link, name string) shop.Product {
		return shop.Product{URL: link, Name: name, Brand: "Anker", MPN: "A8054", Price: dkk(100), VATIncluded: true, Stock: shop.StockIn}
	}
	w.power.finds(found("https://www.power.dk/p-1/", "Anker 543 USB-C kabel hvid"))
	w.computersalg.finds(found("https://www.computersalg.dk/i/1/x", "Anker 543 USB-C kabel sort"))
	i := w.choose(w.add(cableLink).ID, "b")
	if o := at(t, i, "power"); o.State == store.Accepted {
		t.Errorf("a white one for a black one: %s", describeItem(i))
	}
	if o := at(t, i, "computersalg"); o.State != store.Accepted {
		t.Errorf("a black one: %s", describeItem(i))
	}
}

func TestPriceOfAVariantIsAsOldAsTheList(t *testing.T) {
	w := newWorld(t)
	w.bambu.put(rolls)
	i := w.add(rollLink)
	seen := w.now()
	w.bambu.fail(rollLink, shop.ErrBlocked)
	w.pass(10 * 24 * time.Hour)
	w.refreshAll()
	o := w.choose(i.ID, "1").Offers[0]
	if !o.PriceAt.Equal(seen) || !o.Estimate {
		t.Errorf("%+v", o)
	}
}

func TestVariantsBelongToTheirOffer(t *testing.T) {
	w := newWorld(t)
	w.any.put(cables)
	w.proshop.put(card)
	i := w.add(cableLink)
	i, err := w.AddOffer(t.Context(), i.ID, NewOffer{URL: cardLink})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.DeleteOffer(t.Context(), at(t, i, "web:shop.example").ID); err != nil {
		t.Fatal(err)
	}
	if _, err = w.ChooseVariant(t.Context(), i.ID, "b"); code(err) != CodeConflict {
		t.Errorf("got %v", err)
	}
	if o := at(t, w.item(i.ID), "proshop"); o.URL != cardLink || o.Variant != nil {
		t.Errorf("the other shop's offer: %+v", o)
	}
}

func TestVariantThatWasAddedTwice(t *testing.T) {
	w := newWorld(t)
	w.bambu.put(rolls)
	w.bambu.put(roll(1))
	i := w.choose(w.add(rollLink).ID, "1")
	if _, err := w.AddOffer(t.Context(), i.ID, NewOffer{URL: roll(1).URL}); err != nil {
		t.Fatal(err)
	}
	if i = w.choose(i.ID, "2"); len(i.Offers) != 1 || *i.Offers[0].Variant != "White" {
		t.Error(describeItem(i))
	}
}
