package fetchtest_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
)

func TestFakeShops(t *testing.T) {
	c := fetchtest.New(t, fetchtest.Shops{
		"shop.example": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://www.shop.example/p?q="+r.URL.Query().Get("q"), http.StatusMovedPermanently)
		}),
		"www.shop.example": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.RequestURI == "/lan" {
				http.Redirect(w, r, "http://10.0.0.1/", http.StatusFound)
				return
			}
			b, _ := io.ReadAll(r.Body)
			_, _ = w.Write([]byte(r.Method + r.URL.Query().Get("q") + string(b)))
		}),
	})
	res, err := c.Get(context.Background(), "https://shop.example/?q=1")
	if err != nil || string(res.Body) != "GET1" {
		t.Errorf("got %v, %v", res, err)
	}
	res, err = c.PostJSON(context.Background(), "https://www.shop.example/", 5)
	if err != nil || string(res.Body) != "POST5" {
		t.Errorf("got %v, %v", res, err)
	}
	if _, err := c.Get(context.Background(), "https://www.shop.example/lan"); !errors.Is(err, fetch.ErrForbidden) {
		t.Errorf("the guard is off: %v", err)
	}
}
