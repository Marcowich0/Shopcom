package computersalg

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const (
	driveLink  = "https://www.csmegastore.dk/i/9150907/ironwolf-8tb-nas-3-5in-5400rpm-6gb-s-sata-256mb"
	supplyLink = "https://www.csmegastore.dk/i/5014749/mean-well-uhp-350-24-ac-dc-str%C3%B8mforsyning-350-4-w-25-2-v-dc-14-6-a"
)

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

// store plays the shop, and notes the requests.
func store(t *testing.T, asked *[]string) *Connector {
	return New(fetchtest.New(t, fetchtest.Shops{"www.csmegastore.dk": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.RequestURI())
		switch {
		case strings.HasPrefix(r.URL.Path, "/l/0/s"):
			fetchtest.Page(file(t, "search.html")).ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/i/9150907"):
			fetchtest.Page(file(t, "drive.html")).ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/i/5014749"):
			fetchtest.Page(file(t, "supply.html")).ServeHTTP(w, r)
		case r.URL.Path == "/i/1/moved":
			http.Redirect(w, r, "/l/1320/interne-harddiske", http.StatusFound)
		default:
			_, _ = w.Write([]byte("<html><title>Interne harddiske</title></html>"))
		}
	})}))
}

func TestHandles(t *testing.T) {
	for link, want := range map[string]bool{
		driveLink:                               true,
		"https://www.computersalg.dk/i/9150907": true,
		"http://computersalg.dk/i/9150907/x/?utm_source=mail": true,
		"https://www.csmegastore.dk/l/1320/interne-harddiske": false,
		"https://www.csmegastore.dk/i/abc":                    false,
		"https://csmegastore.dk.example.com/i/9150907":        false,
	} {
		if got := New(nil).Handles(parse(t, link)); got != want {
			t.Errorf("%s: got %v", link, got)
		}
	}
}

// A link with the shop's old name gives the same product and the same address.
func TestRead(t *testing.T) {
	for _, link := range []string{driveLink, "https://www.computersalg.dk/i/9150907/old-name?utm_source=mail"} {
		p, err := store(t, new([]string)).Read(context.Background(), parse(t, link))
		if err != nil {
			t.Fatal(err)
		}
		if p.Price == nil || *p.Price != (shop.Money{Minor: 284300, Currency: "DKK"}) || !p.VATIncluded {
			t.Errorf("price %v, VAT %v", p.Price, p.VATIncluded)
		}
		// Free to a parcel locker, 9 kr. to the door.
		if p.Shipping == nil || *p.Shipping != (shop.Money{Minor: 900, Currency: "DKK"}) {
			t.Errorf("shipping %v", p.Shipping)
		}
		got := []string{p.ShopID, p.URL, p.Name, p.Brand, p.MPN, p.EAN, string(p.Stock), p.Delivery}
		want := []string{ID, driveLink, "IRONWOLF 8TB NAS 3.5IN 5400RPM 6GB/S SATA 256MB", "Seagate", "ST8000VN002", "0763649079409", "in_stock", "0-2 days"}
		if !slices.Equal(got, want) {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}

// The total is with delivery to a parcel locker, so without a choice that comes to the
// door the shipping is not known. The first barcode is the shop's own, the second is real.
func TestReadWithoutHomeDelivery(t *testing.T) {
	p, err := store(t, new([]string)).Read(context.Background(), parse(t, supplyLink))
	if err != nil || p.Shipping != nil {
		t.Errorf("shipping %v, %v", p.Shipping, err)
	}
	if p.EAN != "4021087040532" || p.Delivery != "14-21 hverdage" || p.URL != supplyLink {
		t.Errorf("got %+v", p)
	}
}

func TestBestBarcode(t *testing.T) {
	const own, real = "2030885600055", "4021087040532"
	for want, codes := range map[string][]string{
		real:            {own, own, real},
		"0763649079409": {"0763649079409", real},
		own:             {"", own, "2000000381237"},
		"":              {""},
	} {
		if got := best(codes[0], codes[1:]); got != want {
			t.Errorf("%q: got %q", codes, got)
		}
	}
}

func TestReadFailures(t *testing.T) {
	c := store(t, new([]string))
	for link, want := range map[string]error{
		"https://www.csmegastore.dk/i/1/moved": shop.ErrNotFound,
		"https://www.csmegastore.dk/i/2/empty": shop.ErrNotProduct,
		"https://www.csmegastore.dk/l/2/list":  shop.ErrNotProduct,
	} {
		if p, err := c.Read(context.Background(), parse(t, link)); !errors.Is(err, want) {
			t.Errorf("%s: got %+v, %v", link, p, err)
		}
	}
}

// The query has no barcode, so the part number decides. The sibling
// UHP-350R-24 and the lamp are not read.
func TestSearchByPartNumber(t *testing.T) {
	var asked []string
	q := shop.Query{Brand: "mean well", MPN: "uhp-350-24"}
	got, err := store(t, &asked).Search(context.Background(), q)
	if err != nil || len(got) != 1 || got[0].URL != supplyLink {
		t.Fatalf("got %+v, %v", got, err)
	}
	if r := match.Compare(q, got[0]); r.Verdict != match.Same {
		t.Errorf("got %+v", r)
	}
	if len(asked) != 2 || asked[0] != "/l/0/s?sq=uhp-350-24" {
		t.Errorf("asked for %q", asked)
	}
}

// One of the other barcodes on the page is as good as the first.
func TestSearchByAnotherBarcode(t *testing.T) {
	q := shop.Query{EAN: "4021087040532"}
	got, err := store(t, new([]string)).Search(context.Background(), q)
	if err != nil || len(got) != 1 || got[0].EAN != q.EAN || match.Compare(q, got[0]).Verdict != match.Same {
		t.Errorf("got %+v, %v", got, err)
	}
}
