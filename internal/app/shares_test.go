package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func (w *world) share() (Share, PlanOrder) {
	w.t.Helper()
	g := w.plan()
	s, err := w.Share(w.t.Context(), asOrder(g, g.Orders[0]))
	if err != nil {
		w.t.Fatal(err)
	}
	return s, g.Orders[0]
}

func token(s Share) string { return strings.TrimPrefix(s.Path, sharePath) }

func TestShareAnOrder(t *testing.T) {
	w := newWorld(t)
	pictured := card
	pictured.Image = "https://images.example/card.png"
	w.proshop.put(pictured)
	w.computersalg.put(cardElsewhere)
	w.mu.Lock()
	w.pictures[pictured.Image] = []byte("\x89PNG\r\n\x1a\n rest")
	w.mu.Unlock()
	i := w.add(cardLink)
	if _, err := w.ChangeItem(t.Context(), i.ID, ItemChange{Quantity: ptr[int64](2), Notes: ptr("secret note")}); err != nil {
		t.Fatal(err)
	}
	s, planned := w.share()
	if len(token(s)) < 26 || s.LineCount != 1 || s.TotalDKK != planned.TotalDKK {
		t.Fatalf("share: %+v", s)
	}

	o, err := w.SharedOrder(t.Context(), token(s))
	if err != nil {
		t.Fatal(err)
	}
	l := o.Lines[0]
	if o.ShopName != planned.ShopName || o.TotalDKK != planned.TotalDKK || l.Quantity != 2 || l.UnitDKK != 29200 || l.TotalDKK != 58400 || *l.URL != planned.Lines[0].URL || l.ImageURL == nil {
		t.Errorf("order: %+v", o)
	}
	if b, _ := json.Marshal(o); strings.Contains(string(b), "secret") || strings.Contains(string(b), "itemId") {
		t.Errorf("it tells too much: %s", b)
	}
	if kind, _, err := w.SharedImage(t.Context(), token(s), 0); err != nil || kind != "image/png" {
		t.Errorf("picture: %s %v", kind, err)
	}
	for _, line := range []int{-1, 1, 99} {
		if _, _, err := w.SharedImage(t.Context(), token(s), line); code(err) != CodeNotFound {
			t.Errorf("picture %d: %v", line, err)
		}
	}

	// It is the order as it was, also after the item is bought and the server restarts.
	if items, err := w.Items(t.Context()); err != nil || len(items) != 1 {
		t.Error("sharing changed the list")
	}
	g := w.plan()
	if _, err := w.Buy(t.Context(), asOrder(g, g.Orders[0])); err != nil {
		t.Fatal(err)
	}
	w.restart()
	if o, err := w.SharedOrder(t.Context(), token(s)); err != nil || o.TotalDKK != planned.TotalDKK || o.Lines[0].ImageURL == nil {
		t.Errorf("later: %+v %v", o, err)
	}
}

func TestShareEnds(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	i := w.add(cardLink)
	gone := func(what, token string) {
		t.Helper()
		if _, err := w.SharedOrder(t.Context(), token); code(err) != CodeNotFound {
			t.Errorf("%s: %v", what, err)
		}
		if _, _, err := w.SharedImage(t.Context(), token, 0); code(err) != CodeNotFound {
			t.Errorf("%s, its picture: %v", what, err)
		}
	}
	gone("no token", "")
	gone("a made-up token", "AAAAAAAAAAAAAAAAAAAAAAAAAA")

	first, _ := w.share()
	w.pass(24 * time.Hour)
	w.refreshAll()
	again, _ := w.share()
	if again.ID != first.ID || again.Path != first.Path || !again.ExpiresAt.After(first.ExpiresAt) {
		t.Errorf("the same order got %+v after %+v", again, first)
	}
	if _, err := w.ChangeItem(t.Context(), i.ID, ItemChange{Quantity: ptr[int64](3)}); err != nil {
		t.Fatal(err)
	}
	other, _ := w.share()
	if other.Path == first.Path {
		t.Error("another order has the same link")
	}

	if err := w.StopSharing(t.Context(), other.ID); err != nil {
		t.Fatal(err)
	}
	gone("stopped", token(other))
	if err := w.StopSharing(t.Context(), other.ID); code(err) != CodeNotFound {
		t.Errorf("stopped twice: %v", err)
	}
	if left, err := w.Shares(t.Context()); err != nil || len(left) != 1 || left[0].ID != first.ID {
		t.Errorf("left: %+v %v", left, err)
	}
	w.pass(shareFor)
	gone("expired", token(first))
	if left, _ := w.Shares(t.Context()); len(left) != 0 {
		t.Errorf("expired, but listed: %+v", left)
	}
}

func TestShareOnlyThePlan(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.add(cardLink)
	g := w.plan()
	for name, change := range map[string]func(*Order){
		"another price":    func(o *Order) { o.Lines[0].UnitDKK-- },
		"another shipping": func(o *Order) { o.ShippingDKK++ },
		"another item":     func(o *Order) { o.Lines[0].ItemID = 999 },
	} {
		o := asOrder(g, g.Orders[0])
		change(&o)
		if _, err := w.Share(t.Context(), o); code(err) != CodeConflict {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.Share(t.Context(), Order{ShopID: "proshop"}); code(err) != CodeInvalid {
		t.Errorf("nothing: %v", err)
	}
	if left, _ := w.Shares(t.Context()); len(left) != 0 {
		t.Errorf("shared: %+v", left)
	}
}

func TestSharedEstimates(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	w.add(cardLink)
	s, planned := w.share()
	if o, _ := w.SharedOrder(t.Context(), token(s)); o.Lines[0].Estimate != planned.Lines[0].Estimate || o.ShippingEstimate != planned.ShippingEstimate {
		t.Errorf("fresh: %+v, planned %+v", o, planned)
	}
	w.proshop.fail(cardLink, context.DeadlineExceeded)
	w.pass(72 * time.Hour)
	s, planned = w.share()
	if o, _ := w.SharedOrder(t.Context(), token(s)); !o.Lines[0].Estimate || !planned.Lines[0].Estimate || o.ShippingEstimate != planned.ShippingEstimate {
		t.Errorf("old: %+v, planned %+v", o, planned)
	}
}
