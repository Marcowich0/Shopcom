//go:build live

package livetest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/avcables"
	"github.com/Marcowich0/Shopcom/internal/shop/computersalg"
	"github.com/Marcowich0/Shopcom/internal/shop/power"
	"github.com/Marcowich0/Shopcom/internal/shop/proshop"
)

// client is shared, as in the app, since the pacing lives in it.
var client = fetch.New(fetch.Options{})

func read(t *testing.T, c shop.Connector, link string) shop.Product {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Handles(u) {
		t.Fatalf("%s does not handle %s", c.Name(), link)
	}
	p, err := c.Read(context.Background(), u)
	if err != nil {
		t.Fatalf("read %s: %v", link, err)
	}
	t.Logf("read   %s", describe(p))
	if p.Name == "" || p.Price == nil || p.Image == "" || p.Stock == shop.StockUnknown {
		t.Errorf("%s: something is missing: %+v", link, p)
	}
	return p
}

func queryFor(p shop.Product) shop.Query {
	return shop.Query{EAN: p.EAN, Brand: p.Brand, MPN: p.MPN, Name: p.Name}
}

// find searches and returns the product that is certainly the same, if there is one.
// Whatever else would be shown to Marc is an error.
func find(t *testing.T, s shop.Searcher, q shop.Query) (same *shop.Product, reason string) {
	t.Helper()
	found, err := s.Search(context.Background(), q)
	if err != nil {
		t.Fatalf("search %s for %+v: %v", s.Name(), q, err)
	}
	if len(found) == 0 {
		t.Logf("search %s: nothing for %+v", s.Name(), q)
	}
	for _, p := range found {
		r := match.Compare(q, p)
		t.Logf("search %s: %s (%s)", describe(p), r.Verdict, r.Reason)
		if r.Verdict == match.Same {
			same, reason = &p, r.Reason
		} else {
			t.Errorf("%s would be suggested", p.Name)
		}
	}
	return same, reason
}

func describe(p shop.Product) string {
	money := func(m *shop.Money) string {
		if m == nil {
			return "unknown"
		}
		return fmt.Sprintf("%d.%02d %s", m.Minor/100, m.Minor%100, m.Currency)
	}
	return fmt.Sprintf("%s: %q %s, shipping %s, %s, %q, EAN %s, %s %s, %s",
		p.ShopID, p.Name, money(p.Price), money(p.Shipping), p.Stock, p.Delivery, p.EAN, p.Brand, p.MPN, p.URL)
}

func TestSanDiskFromProshop(t *testing.T) {
	p := read(t, proshop.New(client), "https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance-microSDSD-100MBs-128GB/2773177")
	if same, reason := find(t, computersalg.New(client), queryFor(p)); same == nil || reason != "Same barcode" {
		t.Errorf("not found by barcode at CS Megastore: %q", reason)
	}
}

func TestIronWolfFromCSMegastore(t *testing.T) {
	p := read(t, computersalg.New(client), "https://www.csmegastore.dk/i/9150907/ironwolf-8tb-nas-3-5in-5400rpm-6gb-s-sata-256mb")
	if same, reason := find(t, proshop.New(client), queryFor(p)); same == nil || reason != "Same barcode" {
		t.Errorf("not found by barcode at Proshop: %q", reason)
	}
}

// The brand and the part number are all that a Farnell link gives.
func TestMeanWellByPartNumber(t *testing.T) {
	q := shop.Query{Brand: "mean well", MPN: "uhp-350-24"}
	same, reason := find(t, computersalg.New(client), q)
	if same == nil || reason != "Same brand and part number" {
		t.Fatalf("not found by part number at CS Megastore: %q", reason)
	}
	// The page lists the shop's own barcode first and the real one after it.
	if _, ok := match.Barcode(same.EAN); !ok {
		t.Errorf("%s is not a real barcode", same.EAN)
	}
	if same, _ := find(t, proshop.New(client), q); same != nil {
		t.Logf("Proshop now has it too")
	}
}

// TestByNameOnly is the hardest case for noise, since nothing but the name is known.
func TestByNameOnly(t *testing.T) {
	q := shop.Query{Brand: "SanDisk", Name: "SanDisk High Endurance microSD 128GB"}
	for _, s := range []shop.Searcher{proshop.New(client), computersalg.New(client)} {
		found, err := s.Search(context.Background(), q)
		if err != nil || len(found) == 0 {
			t.Errorf("%s: %d found, %v", s.Name(), len(found), err)
		}
		for _, p := range found {
			r := match.Compare(q, p)
			t.Logf("search %s: %s (%s)", describe(p), r.Verdict, r.Reason)
			if p.EAN != "0619659173104" {
				t.Errorf("%s: %s would be suggested", s.Name(), p.Name)
			}
		}
	}
}

func TestPower(t *testing.T) {
	c := power.New(client, t.TempDir())
	if _, err := c.Search(context.Background(), shop.Query{Name: "Seagate IronWolf"}); !errors.Is(err, power.ErrNotReady) {
		t.Fatalf("search before the list is there: %v", err)
	}
	start := time.Now()
	for {
		_, err := c.Search(context.Background(), shop.Query{})
		if err == nil {
			break
		}
		if !errors.Is(err, power.ErrNotReady) || time.Since(start) > 5*time.Minute {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
	}
	t.Logf("product list ready after %s", time.Since(start).Round(time.Second))

	p := read(t, proshop.New(client), "https://www.proshop.dk/Harddisk/Seagate-IronWolf-Pro-8TB-Hard-drive-ST8000NT001-SATA-600-35/3130535")
	same, _ := find(t, c, queryFor(p))
	if same == nil {
		t.Fatal("not found at Power")
	}
	read(t, c, same.URL)

	// Power does not have these two, and must not offer something else.
	for _, q := range []shop.Query{
		{EAN: "0619659173104", Brand: "SANDISK", MPN: "SDSQQNR-128G-GN6IA", Name: "SANDISK High Endurance microSD/SD - 100MB/s - 128GB"},
		{EAN: "0763649079409", Brand: "Seagate", MPN: "ST8000VN002", Name: "IRONWOLF 8TB NAS 3.5IN 5400RPM 6GB/S SATA 256MB"},
		{Brand: "mean well", MPN: "uhp-350-24"},
	} {
		if same, _ := find(t, c, q); same != nil {
			t.Logf("Power now has it")
		}
	}
}

func TestAVCablesWithoutProfile(t *testing.T) {
	u, _ := url.Parse("https://av-cables.dk/products/mini-hdmi-til-hdmi-kabel-2-m")
	p, err := avcables.New(client, "").Read(context.Background(), u)
	if !errors.Is(err, avcables.ErrNoProfile) || !errors.Is(err, shop.ErrPartial) || p.Name == "" {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestAVCables(t *testing.T) {
	profile := os.Getenv("SHOPCOM_UCP_PROFILE_URL")
	if profile == "" {
		t.Skip("SHOPCOM_UCP_PROFILE_URL is not set")
	}
	c := avcables.New(client, profile)
	read(t, c, "https://av-cables.dk/products/mini-hdmi-til-hdmi-kabel-2-m")
	same, reason := find(t, c, shop.Query{Brand: "Goobay", MPN: "57811"})
	if same == nil || reason != "Same brand and part number" {
		t.Errorf("not found by part number: %q", reason)
	}
}
