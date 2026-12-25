package app

import (
	"context"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

func (w *world) quantity(itemID, n int64) {
	w.t.Helper()
	if _, err := w.ChangeItem(w.t.Context(), itemID, ItemChange{Quantity: &n}); err != nil {
		w.t.Fatal(err)
	}
}

// bambuGroup returns the plan for Bambu Lab.
func (w *world) bambuGroup() PlanGroup {
	w.t.Helper()
	p, err := w.Plan(w.t.Context())
	if err != nil || len(p.Groups) != 2 {
		w.t.Fatal(p, err)
	}
	return p.Groups[1]
}

func TestOriginalPriceAndVAT(t *testing.T) {
	for name, c := range map[string]struct {
		p        shop.Product
		vat      string
		original *shop.Money
	}{
		"in kroner":              {shop.Product{Price: dkk(100), VATIncluded: true}, "included", nil},
		"without VAT":            {shop.Product{Price: dkk(100)}, "added", dkk(100)},
		"in euro":                {shop.Product{Price: eur(100), VATIncluded: true}, "included", eur(100)},
		"in euro without VAT":    {shop.Product{Price: eur(100)}, "added", eur(100)},
		"with another country's": {shop.Product{Price: eur(105), Listed: eur(100), VATConverted: true, VATIncluded: true}, "converted", eur(100)},
	} {
		w := newWorld(t)
		c.p.URL, c.p.Name = "https://a.example/1", "Thing"
		w.any.put(c.p)
		o := w.add(c.p.URL).Offers[0]
		if o.VAT != c.vat || o.VATAdded != (c.vat == "added") || (o.Original == nil) != (c.original == nil) || o.Original != nil && *o.Original != *c.original {
			t.Errorf("%s: vat=%s added=%v original=%v", name, o.VAT, o.VATAdded, value(o.Original))
		}
	}
}

func TestQuantityPrices(t *testing.T) {
	w := newWorld(t)
	many := card
	many.QuantityPrices = []shop.QuantityPrice{{From: 1, Price: *dkk(1)}, {From: 3, Price: *dkk(30000)}, {From: 5, Price: *dkk(32000)}, {From: 10, Price: *dkk(20000)}}
	w.proshop.put(many)
	w.computersalg.put(cardElsewhere) // 292 kr.
	i := w.add(cardLink)
	if q := at(t, i, "proshop").QuantityPrices; len(q) != 2 || q[0] != (QuantityPrice{3, 30000}) || q[1] != (QuantityPrice{10, 20000}) {
		t.Fatalf("a price that is no discount was kept: %+v", q)
	}
	if q := at(t, i, "computersalg").QuantityPrices; q == nil || len(q) != 0 {
		t.Errorf("without a discount: %#v", q)
	}
	w.quantity(i.ID, 10)
	i = w.item(i.ID)
	if i.Best.ShopID != "proshop" || i.Best.PriceDKK != 20000 || i.Offers[0].ShopID != "proshop" || *i.Offers[0].PriceDKK != 35100 {
		t.Errorf("ten: %+v, %s", i.Best, describeItem(i))
	}
	p := w.plan()
	if l := p.Orders[0].Lines[0]; l.UnitDKK != 20000 || p.ItemsDKK != 200000 {
		t.Errorf("plan: %+v", p)
	}
	b, err := w.Buy(t.Context(), asOrder(p, p.Orders[0]))
	if err != nil || b.ItemsDKK != 200000 {
		t.Fatalf("bought %+v, %v", b, err)
	}
	if err := w.UndoPurchase(t.Context(), b.ID); err != nil {
		t.Fatal(err)
	}
	i = w.change(at(t, i, "proshop").ID, OfferChange{PriceDKK: Value[int64]{true, ptr[int64](25000)}})
	if i.Best.PriceDKK != 25000 || *at(t, i, "proshop").FoundPriceDKK != 35100 {
		t.Errorf("Marc's own price: %+v", i.Best)
	}
}

func TestRollsAreCountedTogether(t *testing.T) {
	w := newWorld(t)
	w.bambu.put(rolls)
	page := roll(1)
	page.Stock = shop.StockIn
	w.bambu.put(page)
	black := w.choose(w.add(rollLink).ID, "1").ID
	white := w.add(page.URL).ID
	w.quantity(black, 3)
	g := w.bambuGroup()
	if o := g.Orders[0]; len(g.Orders) != 1 || o.ItemsDKK != 3*11191+22381 {
		t.Errorf("three and one: %+v", o)
	}
	if b := w.item(black).Best; b.PriceDKK != 11191 {
		t.Errorf("best: %+v", b)
	}
	if _, err := w.Buy(t.Context(), asOrder(g, g.Orders[0])); err != nil {
		t.Fatal(err)
	}
	history, err := w.Purchases(t.Context())
	if err != nil || *history[0].Lines[0].Variant != "White" || *history[0].Lines[1].Variant != "Black" {
		t.Errorf("history: %+v, %v", history, err)
	}
	if err := w.UndoPurchase(t.Context(), history[0].ID); err != nil {
		t.Fatal(err)
	}
	// One that is for later is not in the order.
	if _, err := w.ChangeItem(t.Context(), white, ItemChange{Priority: ptr(Later)}); err != nil {
		t.Fatal(err)
	}
	if g := w.bambuGroup(); g.ItemsDKK != 3*15667 {
		t.Errorf("only three: %+v", g)
	}
}

func TestProductOutsideTheShippingRule(t *testing.T) {
	w := newWorld(t)
	plain, heavy := roll(0), roll(0)
	heavy.URL, heavy.Name, heavy.NoShippingRule = "https://eu.store.bambulab.com/products/printer", "Printer", true
	w.bambu.put(plain)
	w.bambu.put(heavy)
	w.add(plain.URL)
	if o := w.bambuGroup().Orders[0]; o.ShippingSource != "rule" || o.ShippingDKK != 7460 {
		t.Errorf("without it: %+v", o)
	}
	i := w.add(heavy.URL)
	g := w.bambuGroup()
	if o := g.Orders[0]; o.ShippingSource != "default" || o.ShippingDKK != 5000 || !o.ShippingEstimate || !g.Estimate {
		t.Errorf("with it: %+v", o)
	}
	heavy.Shipping = eur(2000)
	w.bambu.put(heavy)
	w.refreshAll()
	g = w.bambuGroup()
	if o := g.Orders[0]; o.ShippingSource != "page" || o.ShippingDKK != 14921 || !o.ShippingEstimate || !g.Estimate {
		t.Errorf("with shipping on the page: %+v", o)
	}
	if _, err := w.SetShipping(t.Context(), "bambulab", ptr[int64](12300), nil); err != nil {
		t.Fatal(err)
	}
	g = w.bambuGroup()
	if o := g.Orders[0]; o.ShippingSource != "rule" || o.ShippingDKK != 12300 || o.ShippingEstimate {
		t.Errorf("Marc's rule: %+v", o)
	}
	if _, err := w.Buy(t.Context(), asOrder(g, g.Orders[0])); err != nil {
		t.Errorf("%s: %v", i.Name, err)
	}
}

func TestCheapestDeliveryIsAnEstimate(t *testing.T) {
	w := newWorld(t)
	unsure := card
	unsure.ShippingUncertain = true
	w.proshop.put(unsure)
	i := w.add(cardLink)
	if p := w.plan(); !p.Orders[0].ShippingEstimate || !p.Orders[0].Estimate || !p.Estimate || p.Orders[0].ShippingDKK != 4500 {
		t.Errorf("plan: %+v", p)
	}
	w.change(i.Offers[0].ID, OfferChange{ShippingDKK: Value[int64]{true, ptr[int64](4500)}})
	if p := w.plan(); p.Estimate {
		t.Errorf("typed by Marc: %+v", p)
	}
}

func TestBuyingWhatIsNoLongerThePlan(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	p := w.plan()
	order := asOrder(p, p.Orders[0])
	refuse := func(what string) {
		t.Helper()
		if _, err := w.Buy(t.Context(), order); code(err) != CodeConflict {
			t.Errorf("%s: %v", what, err)
		}
	}
	w.quantity(i.ID, 5)
	refuse("another quantity")
	w.quantity(i.ID, 1)
	dearer := card
	dearer.Price = dkk(99900)
	w.proshop.put(dearer)
	w.refreshAll()
	refuse("another price")
	w.proshop.put(card)
	w.refreshAll()
	if _, err := w.SetShipping(t.Context(), "proshop", ptr[int64](0), nil); err != nil {
		t.Fatal(err)
	}
	refuse("other shipping")
	if history, err := w.Purchases(t.Context()); err != nil || len(history) != 0 {
		t.Errorf("history: %+v, %v", history, err)
	}
}

// --- Pictures that take their time ---

func TestSlowPictureIsNotGivenUp(t *testing.T) {
	w := newWorld(t)
	const link = "https://img.example/slow.jpg"
	answer := make(chan error)
	w.App.Internet.Get = func(context.Context, string, ...fetch.Option) (*fetch.Response, error) {
		if err := <-answer; err != nil {
			return nil, err
		}
		return &fetch.Response{Body: []byte("\xff\xd8\xff\xe0")}, nil
	}
	i, _, err := w.Add(t.Context(), NewItem{Name: "Thing", ImageURL: link})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := idOf(*i.ImageURL)
	pause := func(want time.Duration) {
		t.Helper()
		_, _, err := w.Image(t.Context(), id)
		if pending, ok := err.(*PendingError); !ok || pending.Wait != want {
			t.Fatalf("got %v", err)
		}
	}
	for _, c := range []struct {
		err  error
		wait time.Duration
	}{
		{context.DeadlineExceeded, slowImagePause},
		{&fetch.BackoffError{Host: "img.example", Until: w.now().Add(slowImagePause + time.Hour)}, time.Hour},
	} {
		answer <- c.err
		pause(c.wait)
		pause(c.wait) // the shop is not asked meanwhile, or this would wait for an answer
		if w.item(i.ID).ImageURL == nil {
			t.Fatal("the picture was given up")
		}
		w.pass(c.wait)
		go w.Image(context.WithoutCancel(t.Context()), id)
	}
	answer <- nil
	if kind, _, err := w.Image(t.Context(), id); err != nil || kind != "image/jpeg" {
		t.Errorf("%s, %v", kind, err)
	}
}

func TestPictureThatFailsIsGivenUp(t *testing.T) {
	w := newWorld(t)
	i, _, err := w.Add(t.Context(), NewItem{Name: "Thing", ImageURL: "https://img.example/none.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "it is given up", func() bool { return w.item(i.ID).ImageURL == nil })
	var id int64
	err = w.Store.View(t.Context(), func(tx *store.Tx) error {
		items, err := tx.ActiveItems()
		id = items[0].ImageID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.Image(t.Context(), id); code(err) != CodeNotFound {
		t.Error(err)
	}
}
