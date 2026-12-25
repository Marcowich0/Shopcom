package shop

import (
	"context"
	"net/url"
	"testing"
)

type reader struct{ id, host string }

func (r reader) ID() string                                      { return r.id }
func (r reader) Name() string                                    { return r.id }
func (r reader) Group() Group                                    { return GroupCompare }
func (r reader) Handles(u *url.URL) bool                         { return r.host == "" || u.Host == r.host }
func (r reader) Read(context.Context, *url.URL) (Product, error) { return Product{}, nil }

type searcher struct{ reader }

func (searcher) Search(context.Context, Query) ([]Product, error) { return nil, nil }

func TestRegistry(t *testing.T) {
	a, b, any := searcher{reader{"a", "a.example"}}, reader{"b", "b.example"}, reader{"any", ""}
	r := NewRegistry(a, b, any)
	for host, want := range map[string]string{"a.example": "a", "b.example": "b", "c.example": "any"} {
		if got := r.For(&url.URL{Scheme: "https", Host: host}); got == nil || got.ID() != want {
			t.Errorf("For(%s) = %v, want %s", host, got, want)
		}
	}
	if NewRegistry(a).For(&url.URL{Host: "c.example"}) != nil {
		t.Error("an unknown shop got a connector")
	}
	if r.ByID("b") != Connector(b) || r.ByID("x") != nil {
		t.Error("ByID is wrong")
	}
	if s := r.Searchers(); len(s) != 1 || s[0].ID() != "a" {
		t.Errorf("Searchers() = %v", s)
	}
	if len(r.All()) != 3 {
		t.Error("All() is wrong")
	}
}

func TestMinorDigits(t *testing.T) {
	for c, want := range map[string]int{"DKK": 2, "EUR": 2, "HUF": 2, "JPY": 0, "ISK": 0, "KWD": 3, "": 2} {
		if got := MinorDigits(c); got != want {
			t.Errorf("MinorDigits(%q) = %d, want %d", c, got, want)
		}
	}
}
