package app

import (
	"strings"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

func (w *world) label(id int64, buyer string, project int64) {
	w.t.Helper()
	if _, err := w.ChangeItem(w.t.Context(), id, ItemChange{Buyer: &buyer, ProjectID: &project}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) project(name string) int64 {
	w.t.Helper()
	p, _, err := w.AddProject(w.t.Context(), name)
	if err != nil {
		w.t.Fatal(err)
	}
	return p.ID
}

func (w *world) copy(id int64) Item {
	w.t.Helper()
	i, err := w.CopyItem(w.t.Context(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return i
}

// groups returns the groups of the plan that have orders.
func (w *world) groups() (out []PlanGroup) {
	w.t.Helper()
	p, err := w.Plan(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	for _, g := range p.Groups {
		if len(g.Orders) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func TestProjectNames(t *testing.T) {
	w := newWorld(t)
	first, created, err := w.AddProject(t.Context(), "  Øl   bryg ")
	if err != nil || !created || first.Name != "Øl bryg" {
		t.Fatal(first, created, err)
	}
	if again, created, err := w.AddProject(t.Context(), "øL BRYG"); err != nil || created || again != first {
		t.Error(again, created, err)
	}
	for _, name := range []string{"", "  ", strings.Repeat("x", maxProject+1)} {
		if _, _, err := w.AddProject(t.Context(), name); code(err) != CodeInvalid {
			t.Errorf("%q: %v", name, err)
		}
	}
	other := w.project("Printer")
	if _, err := w.RenameProject(t.Context(), other, "øl bryg"); code(err) != CodeConflict {
		t.Error(err)
	}
	if p, err := w.RenameProject(t.Context(), first.ID, "ØL bryg"); err != nil || p.Name != "ØL bryg" {
		t.Error("only the capitals:", p, err)
	}
	if _, err := w.RenameProject(t.Context(), 999, "New"); code(err) != CodeNotFound {
		t.Error(err)
	}
}

func TestLabels(t *testing.T) {
	w := newWorld(t)
	i, _, err := w.Add(t.Context(), NewItem{Name: "Glue"})
	if err != nil || i.Buyer != store.Personal || i.Project != nil {
		t.Fatalf("a new item: %+v, %v", i, err)
	}
	p := w.project("Printer")
	w.label(i.ID, store.Company, p)
	if i = w.item(i.ID); i.Buyer != store.Company || i.Project == nil || i.Project.Name != "Printer" {
		t.Errorf("labelled: %+v", i)
	}
	if _, err := w.ChangeItem(t.Context(), i.ID, ItemChange{Buyer: ptr("nobody")}); code(err) != CodeInvalid {
		t.Error(err)
	}
	if _, err := w.ChangeItem(t.Context(), i.ID, ItemChange{ProjectID: ptr[int64](999)}); code(err) != CodeInvalid {
		t.Error(err)
	}
	if err := w.DeleteProject(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if i = w.item(i.ID); i.Buyer != store.Company || i.Project != nil {
		t.Errorf("after deleting the project: %+v", i)
	}
}

// Together the card and the plug reach free shipping at Computersalg. Apart they don't.
func TestBuyersOrderApart(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	mine := w.add(cardLink)
	theirs := w.copy(mine.ID)
	w.label(theirs.ID, store.Company, 0)

	gs := w.groups()
	if len(gs) != 2 || gs[0].Buyer != store.Personal || gs[1].Buyer != store.Company {
		t.Fatalf("groups: %+v", gs)
	}
	for n, id := range []int64{mine.ID, theirs.ID} {
		if g := gs[n]; g.TotalDKK != 29200+4900 || len(g.Orders) != 1 || len(g.Orders[0].Lines) != 1 || g.Orders[0].Lines[0].ItemID != id {
			t.Errorf("%s: %+v", g.Buyer, g)
		}
	}

	bought, err := w.Buy(t.Context(), asOrder(gs[1], gs[1].Orders[0]))
	if err != nil || bought.Buyer != store.Company || bought.TotalDKK != 34100 {
		t.Fatal(bought, err)
	}
	if gs = w.groups(); len(gs) != 1 || gs[0].Buyer != store.Personal || gs[0].TotalDKK != 34100 {
		t.Errorf("left: %+v", gs)
	}
	// It was for Marc himself after all, and undoing it remembers that.
	if p, err := w.ChangePurchase(t.Context(), bought.ID, PurchaseChange{Buyer: ptr(store.Personal)}); err != nil || p.Buyer != store.Personal {
		t.Error(p, err)
	}
	if err := w.UndoPurchase(t.Context(), bought.ID); err != nil {
		t.Fatal(err)
	}
	if i := w.item(theirs.ID); i.Buyer != store.Personal {
		t.Errorf("came back for the %s", i.Buyer)
	}
}

func TestSameProductForTwoProjects(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	first := w.add(cardLink)
	reads, searches := w.proshop.readCount(cardLink), len(w.computersalg.queries())
	second := w.copy(first.ID)
	if second.ID == first.ID || second.Quantity != 1 || second.OfferCount != 2 || second.Status != statusReady || len(second.History) != 2 || searched(second)["computersalg"] != store.Found {
		t.Errorf("the copy: %s, history %v", describeItem(second), second.History)
	}
	if w.proshop.readCount(cardLink) != reads || len(w.computersalg.queries()) != searches {
		t.Error("a shop was asked for the copy")
	}
	if _, err := w.ChangeItem(t.Context(), second.ID, ItemChange{Quantity: ptr[int64](3)}); err != nil {
		t.Fatal(err)
	}
	a, b := w.project("A"), w.project("B")
	w.label(first.ID, store.Personal, a)
	w.label(second.ID, store.Personal, b)

	gs := w.groups()
	if len(gs) != 1 || len(gs[0].Orders) != 1 || len(gs[0].Orders[0].Lines) != 2 || gs[0].TotalDKK != 4*29200 {
		t.Fatalf("plan: %+v", gs)
	}
	bought, err := w.Buy(t.Context(), asOrder(gs[0], gs[0].Orders[0]))
	if err != nil || len(bought.Lines) != 2 {
		t.Fatal(bought, err)
	}
	o, err := w.Projects(t.Context())
	if err != nil || len(o.Projects) != 2 || o.Projects[0].Spent.PersonalDKK != 29200 || o.Projects[1].Spent.PersonalDKK != 3*29200 {
		t.Errorf("overview: %+v, %v", o, err)
	}
	if _, err := w.ChangePurchase(t.Context(), bought.ID, PurchaseChange{Projects: map[int64]int64{first.ID: 999}}); code(err) != CodeInvalid {
		t.Error(err)
	}
	if _, err := w.ChangePurchase(t.Context(), bought.ID, PurchaseChange{Projects: map[int64]int64{999: a}}); code(err) != CodeNotFound {
		t.Error(err)
	}
	if _, err := w.ChangePurchase(t.Context(), bought.ID, PurchaseChange{Projects: map[int64]int64{first.ID: b, second.ID: 0}}); err != nil {
		t.Error(err)
	}
	if o, _ = w.Projects(t.Context()); o.Projects[0].BoughtCount != 0 || o.Projects[1].Spent.PersonalDKK != 29200 || o.None.Spent.PersonalDKK != 3*29200 {
		t.Errorf("after correcting: %+v", o)
	}
}

// A page is read once for all items that show it, and a shop added later is for all.
func TestCopiesStayTheSame(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	first := w.add(cardLink)
	second := w.copy(first.ID)

	reads := w.proshop.readCount(cardLink)
	cheaper := card
	cheaper.Price = dkk(30000)
	w.proshop.put(cheaper)
	w.refreshAll()
	if n := w.proshop.readCount(cardLink) - reads; n != 1 {
		t.Errorf("the page was read %d times", n)
	}
	w.computersalg.put(cardElsewhere)
	if _, created, err := w.Add(t.Context(), NewItem{URL: cardElsewhere.URL}); err != nil || created {
		t.Error(created, err)
	}
	for _, id := range []int64{first.ID, second.ID} {
		i := w.settled(id)
		if *at(t, i, "proshop").PriceDKK != 30000 || *at(t, i, "computersalg").PriceDKK != 29200 {
			t.Error(describeItem(i))
		}
	}
	if gs := w.groups(); len(gs) != 1 || len(gs[0].Orders) != 1 || len(gs[0].Orders[0].Lines) != 2 {
		t.Errorf("plan: %+v", gs)
	}
}

// The discount for several counts everything in one order, and personal and company are
// never one order.
func TestQuantityDiscountPerBuyer(t *testing.T) {
	w := newWorld(t)
	link := "https://eu.store.bambulab.com/products/pla?id=1"
	w.bambu.put(shop.Product{URL: link, Name: "PLA", Price: dkk(20000), VATIncluded: true, Stock: shop.StockIn,
		QuantityPrices: []shop.QuantityPrice{{From: 4, Price: *dkk(15000)}}})
	first := w.add(link)
	second := w.copy(first.ID)
	for _, id := range []int64{first.ID, second.ID} {
		if _, err := w.ChangeItem(t.Context(), id, ItemChange{Quantity: ptr[int64](2)}); err != nil {
			t.Fatal(err)
		}
	}
	if gs := w.groups(); len(gs) != 1 || gs[0].ItemsDKK != 4*15000 {
		t.Errorf("together: %+v", gs)
	}
	w.label(second.ID, store.Company, 0)
	if gs := w.groups(); len(gs) != 2 || gs[0].ItemsDKK != 2*20000 || gs[1].ItemsDKK != 2*20000 {
		t.Errorf("apart: %+v", gs)
	}
}

func TestOverview(t *testing.T) {
	w := newWorld(t)
	p := w.project("Shed")
	for _, i := range []struct {
		buyer   string
		project int64
		price   *int64
	}{{store.Personal, p, ptr[int64](1000)}, {store.Company, p, ptr[int64](500)}, {store.Personal, p, nil}, {store.Personal, 0, ptr[int64](70)}} {
		item, _, err := w.Add(t.Context(), NewItem{Name: "Thing", ShopName: "Shop", PriceDKK: i.price, Quantity: ptr[int64](2), Priority: ptr(Later)})
		if err != nil {
			t.Fatal(err)
		}
		w.label(item.ID, i.buyer, i.project)
	}
	o, err := w.Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Costs{Planned: Split{2000, 1000}, ListCount: 3, UnpricedCount: 1}); len(o.Projects) != 1 || o.Projects[0].Costs != want {
		t.Errorf("project: %+v", o.Projects)
	}
	if want := (Costs{Planned: Split{140, 0}, ListCount: 1}); o.None != want {
		t.Errorf("none: %+v", o.None)
	}
}

// Without a link, two products at one price in one shop are still two products.
func TestTypedItemsAreNotTwins(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"Bolt", "Nut"} {
		if _, _, err := w.Add(t.Context(), NewItem{Name: name, ShopName: "Shop", PriceDKK: ptr[int64](100)}); err != nil {
			t.Fatal(err)
		}
	}
	gs := w.groups()
	if len(gs) != 1 || len(gs[0].Orders) != 1 || len(gs[0].Orders[0].Lines) != 2 || gs[0].Orders[0].Lines[0].Name == gs[0].Orders[0].Lines[1].Name {
		t.Errorf("plan: %+v", gs)
	}
}
