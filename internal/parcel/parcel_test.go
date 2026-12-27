package parcel

import "testing"

func TestReplaces(t *testing.T) {
	for _, c := range []struct {
		old, next Status
		newer     bool
		want      bool
	}{
		{Ordered, Shipped, true, true},
		{Ordered, Shipped, false, true}, // it was sent, whenever we hear of it
		{Shipped, Ordered, true, false},
		{Shipped, Shipped, true, true},
		{Ready, OutToday, true, false},
		{Shipped, Problem, true, true},
		{Shipped, Problem, false, false}, // that was solved since
		{Problem, Shipped, true, true},
		{Problem, Shipped, false, false},
		{Problem, Delivered, false, true},
		{Delivered, Problem, true, false},
		{Delivered, Shipped, true, false},
		{Delivered, Delivered, true, true},
	} {
		if got := c.next.Replaces(c.old, c.newer); got != c.want {
			t.Errorf("%s after %s (newer: %t): %t", c.next, c.old, c.newer, got)
		}
	}
	if Status("lost").Valid() || !Ready.Valid() {
		t.Error("Valid")
	}
}
