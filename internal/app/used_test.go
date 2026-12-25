package app

import (
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/store"
)

func TestUsedGoodsAreNeverAcceptedByThemselves(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	used := cardElsewhere
	used.Name = "Used: " + used.Name
	w.computersalg.put(used)
	i := w.add(cardLink)
	if o := at(t, i, "computersalg"); o.State != store.Suggested {
		t.Fatalf("a used product with the same barcode: %s", describeItem(i))
	}
	// It is judged again from what is stored, which must come to the same.
	if _, err := w.SearchItem(t.Context(), i.ID); err != nil {
		t.Fatal(err)
	}
	if o := at(t, w.settled(i.ID), "computersalg"); o.State != store.Suggested {
		t.Errorf("after another search: %s", describeItem(w.item(i.ID)))
	}

	// Marc can still add it himself.
	i = w.add(used.URL)
	if i.Name != used.Name || at(t, i, "computersalg").State != store.Accepted {
		t.Errorf("a used product added by its link: %s", describeItem(i))
	}
}

func TestAcceptedOfferThatBecomesUsed(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.computersalg.put(cardElsewhere)
	i := w.add(cardLink)
	if o := at(t, i, "computersalg"); o.State != store.Accepted {
		t.Fatal(describeItem(i))
	}
	used := cardElsewhere
	used.Name = "Refurbished: " + used.Name
	used.Price = dkk(100)
	w.computersalg.put(used)
	w.refreshAll()
	if o := at(t, w.item(i.ID), "computersalg"); o.State != store.Suggested {
		t.Errorf("got %s", describeItem(w.item(i.ID)))
	}
}

func TestRefusingShopIsTriedLater(t *testing.T) {
	w := newWorld(t)
	until := w.now().Add(3600e9)
	p := w.describe("proshop", &fetch.BackoffError{Host: "proshop.dk", Until: until, Refused: true})
	if !p.passing() || !p.retryAt.Equal(until) {
		t.Errorf("got %+v", p)
	}
}
