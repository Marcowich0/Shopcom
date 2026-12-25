package proshop

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/lookup"
)

const driveLink = "https://www.proshop.dk/Harddisk/Seagate-IronWolf-8TB-Hard-drive-ST8000VN002-SATA-600-35/3132312"

func parse(t *testing.T, s string) *url.URL {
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

func TestHandles(t *testing.T) {
	for link, want := range map[string]bool{
		driveLink:                       true,
		driveLink + "/?utm_source=mail": true,
		"http://proshop.dk/Hukommelseskort/SANDISK/2773177":        true,
		"https://www.proshop.dk/Damprenser/Kaercher-DEMO/3276828d": true,
		"https://www.proshop.dk/Harddisk":                          false,
		"https://www.proshop.dk/?s=ST8000VN002":                    false,
		"https://www.proshop.se/Harddisk/Seagate/3132312":          false,
		"https://proshop.dk.example.com/Harddisk/Seagate/3132312":  false,
	} {
		if got := New(nil).Handles(parse(t, link)); got != want {
			t.Errorf("%s: got %v", link, got)
		}
	}
}

func TestRead(t *testing.T) {
	c := New(fetchtest.New(t, fetchtest.Shops{"www.proshop.dk": fetchtest.Page(file(t, "product.html"))}))
	p, err := c.Read(context.Background(), parse(t, driveLink+"?utm_source=mail#reviews"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Price == nil || *p.Price != (shop.Money{Minor: 315600, Currency: "DKK"}) || !p.VATIncluded {
		t.Errorf("price %v, VAT %v", p.Price, p.VATIncluded)
	}
	if p.Shipping == nil || p.Shipping.Minor != 0 || !p.ShippingUncertain {
		t.Errorf("shipping %v", p.Shipping)
	}
	if time.Since(p.FetchedAt) > time.Minute {
		t.Errorf("fetched at %v", p.FetchedAt)
	}
	got := []string{p.ShopID, p.URL, p.Name, p.Brand, p.MPN, p.EAN, string(p.Stock), p.Delivery, p.Image}
	want := []string{ID, driveLink, `Seagate IronWolf - 8TB - Harddisk - ST8000VN002 - SATA-600 - 3.5"`, "Seagate", "ST8000VN002", "0763649079409",
		"out_of_stock", "17-18 days", "https://www.proshop.dk/Images/915x900/3132312_d1c3950af1c3.jpg"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A used product has the codes of the new one, and must not be taken for it.
func TestReadUsed(t *testing.T) {
	const link = "https://www.proshop.dk/Harddisk/Seagate-IronWolf-DEMO/3132312d"
	name := `Seagate IronWolf - 8TB - Harddisk - ST8000VN002 - SATA-600 - 3.5\"`
	for on, want := range map[string]string{
		name:             `Used: Seagate IronWolf - 8TB - Harddisk - ST8000VN002 - SATA-600 - 3.5"`,
		name + " *DEMO*": `Seagate IronWolf - 8TB - Harddisk - ST8000VN002 - SATA-600 - 3.5" *DEMO*`,
	} {
		page := strings.ReplaceAll(strings.ReplaceAll(file(t, "product.html"), driveLink, link), `"name": "`+name, `"name": "`+on)
		c := New(fetchtest.New(t, fetchtest.Shops{"www.proshop.dk": fetchtest.Page(page)}))
		p, err := c.Read(context.Background(), parse(t, link))
		if err != nil || p.Name != want || p.URL != link {
			t.Errorf("got %q at %s, %v", p.Name, p.URL, err)
		}
		wanted := shop.Query{EAN: "0763649079409", Brand: "Seagate", MPN: "ST8000VN002", Name: "Seagate IronWolf 8TB"}
		if r := match.Compare(wanted, p); r.Verdict == match.Same {
			t.Errorf("%s: %s", p.Name, r.Reason)
		}
	}
}

func TestReadFailures(t *testing.T) {
	c := New(fetchtest.New(t, fetchtest.Shops{"www.proshop.dk": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a/moved/1":
			http.Redirect(w, r, "/Harddisk", http.StatusMovedPermanently)
		case "/a/gone/2":
			http.NotFound(w, r)
		case "/a/blocked/3":
			w.WriteHeader(http.StatusForbidden)
		default:
			_, _ = w.Write([]byte("<html><title>Harddisk</title><h1>Harddisk</h1></html>"))
		}
	})}))
	for link, want := range map[string]error{
		"https://www.proshop.dk/a/moved/1":   shop.ErrNotFound,
		"https://www.proshop.dk/a/gone/2":    shop.ErrNotFound,
		"https://www.proshop.dk/a/blocked/3": shop.ErrBlocked,
		"https://www.proshop.dk/a/empty/4":   shop.ErrNotProduct,
		"https://www.proshop.dk/Harddisk":    shop.ErrNotProduct,
	} {
		if p, err := c.Read(context.Background(), parse(t, link)); !errors.Is(err, want) {
			t.Errorf("%s: got %+v, %v", link, p, err)
		}
	}
}

// shelf plays the shop with one drive, and notes the requests.
func shelf(t *testing.T, asked *[]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.RequestURI())
		switch {
		case r.URL.Path != "/":
			fetchtest.Page(file(t, "product.html")).ServeHTTP(w, r)
		case r.URL.Query().Get("s") == "ST8000VN002", r.URL.Query().Get("s") == "0763649079409":
			fetchtest.Page(file(t, "search.html")).ServeHTTP(w, r)
		default:
			http.NotFound(w, r) // the shop's way to say that nothing fits
		}
	})
}

func TestSearch(t *testing.T) {
	var asked []string
	c := New(fetchtest.New(t, fetchtest.Shops{"www.proshop.dk": shelf(t, &asked)}))
	q := shop.Query{EAN: "763649079409", Brand: "Seagate", MPN: "ST8000VN002", Name: "IRONWOLF 8TB NAS"}
	got, err := c.Search(context.Background(), q)
	if err != nil || len(got) != 1 || got[0].URL != driveLink {
		t.Fatalf("got %+v, %v", got, err)
	}
	if want := []string{"/?s=0763649079409", "/Harddisk/Seagate-IronWolf-8TB-Hard-drive-ST8000VN002-SATA-600-35/3132312"}; !slices.Equal(asked, want) {
		t.Errorf("asked for %q", asked)
	}
}

func TestSearchWithoutResults(t *testing.T) {
	var asked []string
	c := New(fetchtest.New(t, fetchtest.Shops{"www.proshop.dk": shelf(t, &asked)}))
	got, err := c.Search(context.Background(), shop.Query{Brand: "Mean Well", MPN: "UHP-350-24", Name: "Mean Well UHP-350-24"})
	if err != nil || len(got) != 0 || len(asked) != 1 {
		t.Errorf("got %+v, %v after %q", got, err, asked)
	}
}

func TestResultList(t *testing.T) {
	c := New(fetchtest.New(t, fetchtest.Shops{"www.proshop.dk": fetchtest.Page(file(t, "search.html"))}))
	got, err := c.list(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	// The used one and the gift card in the menu are left out.
	want := []lookup.Candidate{
		{ID: "3218852", URL: "https://www.proshop.dk/Haarpleje/Wella-Professionals-EIMI-Pearl-Styler-150-ml/3218852", Name: "Wella - Professionals EIMI Pearl Styler 150 ml", MPN: "8005610588285"},
		{ID: "3132312", URL: driveLink, Name: `Seagate IronWolf - 8TB - Harddisk - ST8000VN002 - SATA-600 - 3.5"`, MPN: "ST8000VN002"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}
