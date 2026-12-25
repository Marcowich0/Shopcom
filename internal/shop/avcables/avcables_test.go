package avcables

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const (
	profile   = "https://agent.example/profile.json"
	cableLink = "https://av-cables.dk/products/mini-hdmi-til-hdmi-kabel-2-m"
	nothing   = `{"jsonrpc":"2.0","id":1,"result":{"isError":false,"structuredContent":{"products":[]}}}`
)

func parseLink(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func file(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// call is what a request asks for.
type call struct {
	Params struct {
		Name      string
		Arguments struct {
			Meta struct {
				Agent struct{ Profile string } `json:"ucp-agent"`
			}
			Catalog struct {
				Query   string
				Filters struct{ Available bool }
			}
		}
	}
}

// store plays the interface: answer gets each call and returns a body.
func store(t *testing.T, answer func(call) string) *Connector {
	return New(fetchtest.New(t, fetchtest.Shops{"av-cables.dk": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var c call
		if err := json.Unmarshal(body, &c); err != nil {
			t.Errorf("%s: %v", body, err)
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/ucp/mcp" || c.Params.Name != "search_catalog" || c.Params.Arguments.Meta.Agent.Profile != profile {
			t.Errorf("%s %s %s", r.Method, r.URL, body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, answer(c))
	})}), profile)
}

func TestHandles(t *testing.T) {
	for link, want := range map[string]bool{
		cableLink: true,
		"https://www.av-cables.dk/products/x?variant=1":    true,
		"https://av-cables.dk/collections/hdmi/products/x": true,
		"https://av-cables.dk/en/products/x/":              true,
		"https://av-cables.dk/collections/hdmi":            false,
		"https://av-cables.dk.example.com/products/x":      false,
		"https://av-cables.dk/policies/shipping-policy":    false,
	} {
		if got := New(nil, "").Handles(parseLink(t, link)); got != want {
			t.Errorf("%s: got %v", link, got)
		}
	}
}

func TestRead(t *testing.T) {
	c := store(t, func(c call) string {
		if a := c.Params.Arguments.Catalog; a.Query != "mini hdmi til hdmi kabel 2 m" || !a.Filters.Available {
			t.Errorf("asked for %+v", a)
		}
		return file(t, "search.json")
	})
	p, err := c.Read(context.Background(), parseLink(t, "https://www.av-cables.dk/collections/hdmi/products/mini-hdmi-til-hdmi-kabel-2-m?utm_source=mail"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Price == nil || *p.Price != (shop.Money{Minor: 3900, Currency: "DKK"}) || !p.VATIncluded {
		t.Errorf("price %v", p.Price)
	}
	got := []string{p.ShopID, p.URL, p.Name, p.Variant, string(p.Stock), p.Image, p.Brand, p.EAN, p.MPN}
	want := []string{ID, cableLink, "Mini HDMI til HDMI kabel - 2 m", "", "in_stock", "https://cdn.shopify.com/s/files/1/0949/909048_57811.jpg?v=1779112231", "", "", ""}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Products that are sold out are only in a search of their own.
func TestReadSoldOut(t *testing.T) {
	c := store(t, func(c call) string {
		if c.Params.Arguments.Catalog.Filters.Available {
			return nothing
		}
		return strings.ReplaceAll(file(t, "search.json"), `"available":true`, `"available":false`)
	})
	if p, err := c.Read(context.Background(), parseLink(t, cableLink)); err != nil || p.Stock != shop.StockOut || p.Price == nil {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestReadVariants(t *testing.T) {
	c := store(t, func(call) string { return file(t, "variants.json") })
	p, err := c.Read(context.Background(), parseLink(t, "https://av-cables.dk/products/kabelstrips"))
	if err != nil || p.Price != nil || len(p.Variants) != 2 {
		t.Fatalf("got %+v, %v", p, err)
	}
	if v := p.Variants[1]; v.Name != "Hvid" || v.Price.Minor != 1700 || v.Stock != shop.StockOut {
		t.Errorf("got %+v", v)
	}
	p, err = c.Read(context.Background(), parseLink(t, p.Variants[1].URL))
	if err != nil || p.Variant != "Hvid" || p.Price == nil || p.Price.Minor != 1700 || p.URL != "https://av-cables.dk/products/kabelstrips?variant=102" {
		t.Errorf("got %+v, %v", p, err)
	}
}

// A product that is gone is not for sale, whatever was known about it.
func TestReadUnknown(t *testing.T) {
	calls := 0
	c := store(t, func(call) string { calls++; return nothing })
	p, err := c.Read(context.Background(), parseLink(t, cableLink))
	if !errors.Is(err, shop.ErrNotFound) || errors.Is(err, shop.ErrPartial) || p.Stock != shop.StockOut || p.Name != "mini hdmi til hdmi kabel 2 m" || p.Price != nil || calls != 2 {
		t.Errorf("got %+v, %v after %d calls", p, err, calls)
	}
}

// Without a profile nothing is sent, and the name in the link is still of use.
func TestWithoutProfile(t *testing.T) {
	c := New(fetchtest.New(t, nil), " ")
	p, err := c.Read(context.Background(), parseLink(t, cableLink))
	if !errors.Is(err, shop.ErrPartial) || !errors.Is(err, ErrNoProfile) || !errors.Is(err, shop.ErrNeedsKey) || p.URL != cableLink || p.Name == "" {
		t.Errorf("got %+v, %v", p, err)
	}
	if got, err := c.Search(context.Background(), shop.Query{Name: "Kabel"}); !errors.Is(err, ErrNoProfile) || got != nil {
		t.Errorf("got %v, %v", got, err)
	}
}

// The SKU is the part number and the product is in the brand's collection.
func TestSearchByPartNumber(t *testing.T) {
	var asked []string
	c := store(t, func(c call) string {
		asked = append(asked, c.Params.Arguments.Catalog.Query)
		return file(t, "search.json")
	})
	q := shop.Query{EAN: "4040849578113", Brand: "goobay", MPN: "57811", Name: "Goobay HDMI-kabel"}
	got, err := c.Search(context.Background(), q)
	if err != nil || len(got) != 1 || got[0].URL != cableLink || match.Compare(q, got[0]).Verdict != match.Same {
		t.Errorf("got %+v, %v", got, err)
	}
	if !slices.Equal(asked, []string{"goobay 57811"}) {
		t.Errorf("asked for %q", asked)
	}

	// For another brand the same number proves nothing.
	q.Brand = "Sony"
	got, err = c.Search(context.Background(), q)
	if err != nil || len(got) != 1 || match.Compare(q, got[0]).Verdict == match.Same {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestFailures(t *testing.T) {
	status, body := 422, `{"jsonrpc":"2.0","id":2,"error":{"code":-32001,"message":"UCP discovery failed","data":{"code":"invalid_profile_url","content":"Unable to fetch agent profile"}}}`
	c := New(fetchtest.New(t, fetchtest.Shops{"av-cables.dk": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})}), profile)
	_, err := c.Read(context.Background(), parseLink(t, cableLink))
	if !errors.Is(err, errRefused) || !strings.Contains(err.Error(), "Unable to fetch agent profile") {
		t.Errorf("got %v", err)
	}
	for _, answer := range []string{`{"result":{"isError":true,"content":[{"type":"text","text":"no"}]}}`, `{}`, `{"result":{}}`, `<html>`} {
		status, body = 200, answer
		if _, err := c.Search(context.Background(), shop.Query{Name: "Kabel"}); err == nil {
			t.Errorf("%s: no error", answer)
		}
	}
	status = 429
	var pause *fetch.BackoffError
	if _, err := c.Search(context.Background(), shop.Query{Name: "Kabel"}); !errors.As(err, &pause) {
		t.Errorf("got %v", err)
	}
}
