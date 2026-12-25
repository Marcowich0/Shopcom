package currency

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"reflect"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const feed = `<?xml version="1.0" encoding="UTF-8"?>
<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
	<gesmes:subject>Reference rates</gesmes:subject>
	<gesmes:Sender><gesmes:name>European Central Bank</gesmes:name></gesmes:Sender>
	<Cube>
		<Cube time='2026-12-24'>
			<Cube currency='USD' rate='1.0695'/>
			<Cube currency='JPY' rate='173.21'/>
			<Cube currency='DKK' rate='7.4748'/>
			<Cube currency='CNY' rate='7.1433'/>
		</Cube>
	</Cube>
</gesmes:Envelope>`

func TestFetch(t *testing.T) {
	c := fetchtest.New(t, fetchtest.Shops{"www.ecb.europa.eu": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(feed))
	})})
	r, err := Fetch(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if r.Date != "2026-12-24" || r.Day().Format("2/1 2006") != "24/12 2026" || len(r.PerEUR) != 4 || r.PerEUR["DKK"] != "7.4748" {
		t.Errorf("got %+v", r)
	}
	b, _ := json.Marshal(r)
	var back Rates
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(r, back) {
		t.Errorf("stored as %s, read as %+v, %v", b, back, err)
	}
}

func TestParseRefusesBadFeeds(t *testing.T) {
	for name, body := range map[string]string{
		"html":    "<html><p>Down for maintenance</html>",
		"empty":   "",
		"no date": `<E><Cube><Cube><Cube currency="DKK" rate="7.4"/></Cube></Cube></E>`,
		"no dkk":  `<E><Cube><Cube time="2026-12-24"><Cube currency="USD" rate="1.1"/></Cube></Cube></E>`,
		"zero":    `<E><Cube><Cube time="2026-12-24"><Cube currency="DKK" rate="0"/></Cube></Cube></E>`,
		"huge":    `<E><Cube><Cube time="2026-12-24"><Cube currency="DKK" rate="1e999999999"/></Cube></Cube></E>`,
	} {
		if _, err := Parse([]byte(body)); !errors.Is(err, ErrFeed) {
			t.Errorf("%s: %v, want ErrFeed", name, err)
		}
	}
}

func TestToDKK(t *testing.T) {
	r, err := Parse([]byte(feed))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		minor    int64
		currency string
		want     int64
	}{
		{35100, "DKK", 35100},
		{100, "EUR", 747},    // 7.4748
		{1699, "EUR", 12700}, // 126.996852
		{10000, "EUR", 74748},
		{-100, "EUR", -747},
		{0, "EUR", 0},
		{10695, "USD", 74748},
		{1000, "USD", 6989},   // 69.8906
		{17321, "JPY", 74748}, // no minor unit
		{71433, "CNY", 74748},
	}
	for _, tt := range tests {
		got, err := r.ToDKK(shop.Money{Minor: tt.minor, Currency: tt.currency})
		if err != nil || got != (shop.Money{Minor: tt.want, Currency: "DKK"}) {
			t.Errorf("%d %s = %v, %v, want %d", tt.minor, tt.currency, got, err, tt.want)
		}
	}
	if _, err := r.ToDKK(shop.Money{Minor: 1, Currency: "XYZ"}); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown currency: %v", err)
	}
	if _, err := r.ToDKK(shop.Money{Minor: math.MaxInt64, Currency: "EUR"}); err == nil {
		t.Error("an overflow went unnoticed")
	}
}

func TestRounding(t *testing.T) {
	r := Rates{Date: "2026-12-24", PerEUR: map[string]string{"DKK": "7.5"}}
	for minor, want := range map[int64]int64{1: 8, 3: 23, 2: 15, -1: -8} { // 7.5, 22.5, 15, -7.5
		if got, _ := r.ToDKK(shop.Money{Minor: minor, Currency: "EUR"}); got.Minor != want {
			t.Errorf("%d cent = %d øre, want %d", minor, got.Minor, want)
		}
	}
}

func TestNoRates(t *testing.T) {
	var r Rates
	if got, err := r.ToDKK(shop.Money{Minor: 5, Currency: "DKK"}); err != nil || got.Minor != 5 {
		t.Errorf("DKK without rates: %v, %v", got, err)
	}
	if _, err := r.ToDKK(shop.Money{Minor: 5, Currency: "EUR"}); !errors.Is(err, ErrUnknown) {
		t.Errorf("EUR without rates: %v", err)
	}
	if !r.Day().IsZero() {
		t.Error("no rates, but a day")
	}
}
