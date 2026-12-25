package farnell

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const (
	powerSupply = "https://dk.farnell.com/mean-well/uhp-350-24/power-supply-ac-dc-24v-14-6a/dp/3002717"
	secret      = "k3y+with/odd&chars"
)

// Made from the documentation's sample for response group "large". No real answer has
// been seen.
const answer = `{"premierFarnellPartNumberReturn": {"numberOfResults": 1, "products": [{
 "sku": "3002717", "displayName": "MEAN WELL -  UHP-350-24 - POWER SUPPLY, AC-DC, 24V, 14.6A", "productStatus": "STOCKED",
 "packSize": 1, "unitOfMeasure": "EACH", "id": "pf_DK1_3002717_0",
 "image": {"baseName": "/3002717-40.jpg", "vrntPath": "nio/"},
 "prices": [{"to": 4, "from": 1, "cost": 512.34}, {"to": 1000000000, "from": 5, "cost": 490.5}],
 "vendorName": "MEAN WELL", "brandName": "MEAN WELL", "translatedManufacturerPartNumber": "UHP-350-24", "translatedMinimumOrderQuality": 1,
 "stock": {"level": 12, "leastLeadTime": 63, "status": 1}, "inv": 12}]}}`

// From the documentation: a fuse that is sold from ten pieces, here also out of stock.
const fuse = `{"manufacturerPartNumberSearchReturn": {"numberOfResults": 1, "products": [{
 "sku": "1360825", "displayName": "SCHURTER - 0001.1001 - FUSE, FAST ACTING, CERAMIC, 500MA", "productStatus": "defaultStatus",
 "prices": [{"to": 490, "from": 100, "cost": 0.62}, {"to": 90, "from": 10, "cost": 0.78}],
 "vendorName": "SCHURTER", "translatedManufacturerPartNumber": "0001.1001", "translatedMinimumOrderQuality": 10,
 "image": {"baseName": "/136082507-40.jpg", "vrntPath": "farnell/"},
 "stock": {"level": 0, "leastLeadTime": 63, "status": 0}}]}}`

func connector(t *testing.T, key string, h http.HandlerFunc) *Connector {
	shops := fetchtest.Shops{}
	if h != nil {
		shops["api.element14.com"] = h
	}
	return New(fetchtest.New(t, shops), func() string { return key })
}

func mustURL(t *testing.T, link string) *url.URL {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Without a key nothing is requested, and the link alone is enough to search the other
// shops.
func TestWithoutKey(t *testing.T) {
	c := connector(t, " ", nil)
	p, err := c.Read(context.Background(), mustURL(t, powerSupply+"?ost=uhp"))
	if !errors.Is(err, shop.ErrPartial) || !errors.Is(err, shop.ErrNeedsKey) {
		t.Errorf("error %v", err)
	}
	if p.ShopID != ID || p.Brand != "Mean Well" || p.MPN != "UHP-350-24" || p.Name != "Mean Well UHP-350-24" || p.URL != powerSupply || p.Price != nil {
		t.Errorf("got %+v", p)
	}
	if _, err := c.Read(context.Background(), mustURL(t, "https://dk.farnell.com/dp/3002717")); !errors.Is(err, shop.ErrNeedsKey) || errors.Is(err, shop.ErrPartial) {
		t.Errorf("a link with only the order code: %v", err)
	}
	if _, err := c.Search(context.Background(), shop.Query{MPN: "UHP-350-24"}); !errors.Is(err, shop.ErrNeedsKey) {
		t.Errorf("search: %v", err)
	}
}

func TestReadWithKey(t *testing.T) {
	c := connector(t, secret, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/catalog/products" || q.Get("term") != "id:3002717" || q.Get("callInfo.apiKey") != secret ||
			q.Get("storeInfo.id") != "dk.farnell.com" || q.Get("callInfo.responseDataFormat") != "JSON" {
			t.Errorf("request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	})
	p, err := c.Read(context.Background(), mustURL(t, strings.Replace(powerSupply, "//dk.", "//uk.", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if p.Price == nil || *p.Price != (shop.Money{Minor: 51234, Currency: "DKK"}) || p.VATIncluded || p.Stock != shop.StockIn || p.Delivery != "" ||
		p.MPN != "UHP-350-24" || p.Brand != "MEAN WELL" || p.Name != "MEAN WELL - UHP-350-24 - POWER SUPPLY, AC-DC, 24V, 14.6A" || p.URL != powerSupply ||
		p.Image != "https://dk.farnell.com/productimages/standard/en_US/3002717-40.jpg" {
		t.Errorf("got %+v, price %v", p, p.Price)
	}
}

func TestSearch(t *testing.T) {
	c := connector(t, secret, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("term"); got != "manuPartNum:0001.1001" {
			t.Errorf("term %q", got)
		}
		_, _ = w.Write([]byte(fuse))
	})
	ps, err := c.Search(context.Background(), shop.Query{Brand: "Schurter", MPN: "0001.1001"})
	if err != nil || len(ps) != 1 {
		t.Fatalf("got %+v, %v", ps, err)
	}
	// One fuse cannot be bought, so it has no price.
	p := ps[0]
	if p.Price != nil || p.Stock != shop.StockOut || p.Delivery != "Lead time 63 days, minimum order 10" || p.Brand != "SCHURTER" ||
		p.MPN != "0001.1001" || p.URL != "https://dk.farnell.com/dp/1360825" || p.VATIncluded {
		t.Errorf("got %+v", p)
	}
	if !c.Handles(mustURL(t, p.URL)) {
		t.Error("a link from the search cannot be read again")
	}
	if ps, err := c.Search(context.Background(), shop.Query{EAN: "4006381333931", Name: "Fuse"}); err != nil || len(ps) != 0 {
		t.Errorf("without a part number: %+v, %v", ps, err)
	}
}

// Whatever goes wrong, what the link says is returned, and the key is not.
func TestFailures(t *testing.T) {
	var backoff *fetch.BackoffError
	for name, c := range map[string]struct {
		status int
		body   string
		ok     func(error) bool
	}{
		"refused":   {403, "<h1>Developer Inactive</h1> " + secret, func(err error) bool { return errors.Is(err, shop.ErrKeyRefused) && !errors.Is(err, shop.ErrNeedsKey) }},
		"limit":     {403, "<h1>Developer Over Qps</h1>", func(err error) bool { return errors.As(err, &backoff) }},
		"busy":      {429, "", func(err error) bool { return errors.As(err, &backoff) }},
		"bad":       {400, secret, func(err error) bool { return err != nil }},
		"not json":  {200, "<html>" + secret, func(err error) bool { return err != nil }},
		"no result": {200, `{"Fault":{"Detail":"` + secret + `"}}`, func(err error) bool { return err != nil }},
		"odd shape": {200, `{"xReturn":{"products":"` + secret + `"}}`, func(err error) bool { return err != nil }},
		"unknown":   {200, `{"xReturn":{"numberOfResults":0,"products":[]}}`, func(err error) bool { return errors.Is(err, shop.ErrNotFound) }},
	} {
		conn := connector(t, secret, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		})
		p, err := conn.Read(context.Background(), mustURL(t, powerSupply))
		if !c.ok(err) || errors.Is(err, shop.ErrPartial) {
			t.Errorf("%s: %v", name, err)
		}
		if p.MPN != "UHP-350-24" || p.Brand != "Mean Well" {
			t.Errorf("%s: got %+v", name, p)
		}
		for e := err; e != nil; e = errors.Unwrap(e) {
			var status *fetch.StatusError
			if strings.Contains(e.Error(), secret) || strings.Contains(e.Error(), url.QueryEscape(secret)) || errors.As(e, &status) {
				t.Errorf("%s: the key can leak through %v", name, e)
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conn := connector(t, secret, func(http.ResponseWriter, *http.Request) {})
	if _, err := conn.Read(ctx, mustURL(t, powerSupply)); err == nil || strings.Contains(err.Error(), url.QueryEscape(secret)) {
		t.Errorf("cancelled: %v", err)
	}
}

// A key over its limit is left alone, and another key is not.
func TestLimit(t *testing.T) {
	for body, wait := range map[string]time.Duration{
		"<h1>Developer Over Qps</h1>":                    pauseSecond,
		"<h1>Account Over Queries Per Second Limit</h1>": pauseSecond,
		"<h1>Developer Over Rate</h1>":                   pauseDay,
	} {
		key, asked := secret, 0
		c := connector(t, "", func(w http.ResponseWriter, _ *http.Request) {
			asked++
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(body))
		})
		c.key = func() string { return key }
		for range 3 {
			var pause *fetch.BackoffError
			_, err := c.Search(context.Background(), shop.Query{MPN: "UHP-350-24"})
			if !errors.As(err, &pause) || time.Until(pause.Until) > wait || time.Until(pause.Until) < wait-time.Minute/2 {
				t.Errorf("%s: got %v", body, err)
			}
		}
		if asked != 1 {
			t.Errorf("%s: asked %d times", body, asked)
		}
		key = "another"
		_, _ = c.Search(context.Background(), shop.Query{MPN: "UHP-350-24"})
		if asked != 2 {
			t.Errorf("%s: a new key was not tried", body)
		}
		c.rested, key = time.Now(), "another"
		_, _ = c.Search(context.Background(), shop.Query{MPN: "UHP-350-24"})
		if asked != 3 {
			t.Errorf("%s: the pause does not end", body)
		}
	}
}

func TestParseLink(t *testing.T) {
	for in, want := range map[string]link{
		powerSupply: {"Mean Well", "UHP-350-24", "3002717", "/mean-well/uhp-350-24/power-supply-ac-dc-24v-14-6a/dp/3002717"},
		"https://dk.farnell.com/en-DK/te-connectivity/1-480700-0/housing/dp/3041232?st=x": {"TE Connectivity", "1-480700-0", "3041232", "/te-connectivity/1-480700-0/housing/dp/3041232"},
		"https://uk.farnell.com/stmicroelectronics/lm339adt/comparator/dp/1234567rl":      {"STMicroelectronics", "LM339ADT", "1234567RL", "/stmicroelectronics/lm339adt/comparator/dp/1234567rl"},
		"https://dk.farnell.com/dp/3002717":                                               {"", "", "3002717", "/dp/3002717"},
	} {
		if got, ok := parseLink(mustURL(t, in)); !ok || got != want {
			t.Errorf("parseLink(%s) = %+v, %v", in, got, ok)
		}
	}
	for _, in := range []string{
		"https://dk.farnell.com/", "https://dk.farnell.com/c/power-supplies", "https://dk.farnell.com/mean-well/dp/",
		"https://farnell.com.evil.example/a/b/c/dp/3002717", "https://dk.farnell.com/a/b/c/dp/..%2f",
	} {
		if got, ok := parseLink(mustURL(t, in)); ok {
			t.Errorf("parseLink(%s) = %+v", in, got)
		}
	}
}
