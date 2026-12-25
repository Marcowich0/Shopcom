package power

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// Real links from the sitemap. The links and names were written by the shop.
var links = []string{
	"/mobil-og-foto/mobiltilbehoer/hukommelseskort-og-kortlaesere/lexar-high-endurance-microsdxc-hukommelseskort-64-gb/p-4302394/",
	"/mobil-og-foto/mobiltilbehoer/hukommelseskort-og-kortlaesere/lexar-high-endurance-microsdxc-hukommelseskort-128-gb/p-4302396/",
	"/computere-og-tablets/datakomponenter/interne-harddiske/seagate-ironwolf-st3000vn006-nas-harddisk-3-tb/p-4208648/",
	"/computere-og-tablets/datakomponenter/interne-harddiske/seagate-ironwolf-pro-st8000nt001-nas-harddisk-8-tb/p-4541934/",
	"/tv-og-lyd/hovedtelefoner/sony-wh-1000xm5-traadloese-stoejreducerende-hovedtelefoner-sort/p-1000001/",
	"/tv-og-lyd/hovedtelefoner/sony-wh-1000xm5-traadloese-stoejreducerende-hovedtelefoner-blaa/p-1000002/",
	"/hus-og-outdoor/lyskaeder/star-trading-293-e14-basic-lampeledning-35m-hvid/p-100050/",
	"/tv-og-lyd/kabler/senz-8k-hdmi-kabel-2-m-sort/p-1000003/",
	"/hus-og-outdoor/rengoering-og-stoevsugning/dampvaskere/karcher-sc-4-easy-fix-damprenser/p-3448465/",
}

const cardLink = "https://www.power.dk/mobil-og-foto/mobiltilbehoer/hukommelseskort-og-kortlaesere/lexar-high-endurance-microsdxc-hukommelseskort-128-gb/p-4302396/"

func parse(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func sample() *index { return &index{paths: strings.Join(links, "\n") + "\n", made: time.Now()} }

// site plays the shop. While broken is set, one part of the product list is missing.
type fakeSite struct {
	broken atomic.Bool
	lists  atomic.Int32
}

func (f *fakeSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	list := func(tag string, locs []string) {
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<?xml version="1.0" encoding="utf-8"?><set xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		for _, l := range locs {
			fmt.Fprintf(w, "<%s><loc>https://www.power.dk%s</loc><lastmod>2026-12-25</lastmod></%s>", tag, l, tag)
		}
		fmt.Fprint(w, "</set>")
	}
	switch r.URL.Path {
	case "/services/sitemap.xml":
		f.lists.Add(1)
		list("sitemap", []string{"/services/sitemap/cms.xml", "/services/sitemap/products-1.xml", "/services/sitemap/products-2.xml"})
	case "/services/sitemap/products-1.xml":
		list("url", append([]string{"/not-a-product/"}, links...))
	case "/services/sitemap/products-2.xml":
		if f.broken.Load() {
			http.NotFound(w, r)
			return
		}
		var many []string
		for i := range fewest {
			many = append(many, fmt.Sprintf("/hvidevarer/filtre/kulfilter-type-%d/p-%d/", i, 200000+i))
		}
		list("url", many)
	case "/mobil-og-foto/mobiltilbehoer/hukommelseskort-og-kortlaesere/lexar-high-endurance-microsdxc-hukommelseskort-128-gb/p-4302396/":
		b, _ := os.ReadFile("testdata/product.html")
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

// settle waits for a running download.
func (c *Connector) settle() {
	c.mu.Lock()
	running := c.updating
	c.mu.Unlock()
	if running != nil {
		<-running
	}
}

func connector(t *testing.T, f *fakeSite, dir string) *Connector {
	c := New(fetchtest.New(t, fetchtest.Shops{"www.power.dk": f}), dir)
	t.Cleanup(c.settle)
	return c
}

func TestHandles(t *testing.T) {
	for link, want := range map[string]bool{
		cardLink:                                 true,
		"https://power.dk/a/b/p-4302396?utm_x=1": true,
		"https://www.power.dk/p-4302396/":        false,
		"https://www.power.dk/c/1340/computere/": false,
		"https://www.power.no/a/b/p-4302396/":    false,
	} {
		if got := New(nil, "").Handles(parse(t, link)); got != want {
			t.Errorf("%s: got %v", link, got)
		}
	}
}

func TestRead(t *testing.T) {
	c := connector(t, &fakeSite{}, t.TempDir())
	p, err := c.Read(context.Background(), parse(t, cardLink+"?utm_source=mail"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Price == nil || p.Price.Minor != 69900 || p.Shipping == nil || p.Shipping.Minor != 4900 || !p.ShippingUncertain || !p.VATIncluded {
		t.Errorf("price %v, shipping %v", p.Price, p.Shipping)
	}
	got := []string{p.ShopID, p.URL, p.Name, p.Brand, p.MPN, p.EAN, string(p.Stock)}
	want := []string{ID, cardLink, "Lexar High-Endurance MicroSDXC-hukommelseskort, 128 GB", "Lexar", "LMSHGED128G-BCNNG", "843367128990", "in_stock"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if _, err := c.Read(context.Background(), parse(t, "https://www.power.dk/a/gone/p-1/")); !errors.Is(err, shop.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestSearchStartsTheDownload(t *testing.T) {
	f, dir := &fakeSite{}, t.TempDir()
	c := connector(t, f, dir)
	q := shop.Query{EAN: "0843367128990", Brand: "Lexar", Name: "Lexar High-Endurance microSDXC 128GB"}
	if got, err := c.Search(context.Background(), q); !errors.Is(err, ErrNotReady) || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
	c.settle()
	got, err := c.Search(context.Background(), q)
	if err != nil || len(got) != 1 || got[0].URL != cardLink || match.Compare(q, got[0]).Verdict != match.Same {
		t.Fatalf("got %+v, %v", got, err)
	}

	// The next start reads the file.
	again := connector(t, f, dir)
	if got, err := again.Search(context.Background(), q); err != nil || len(got) != 1 {
		t.Errorf("after a restart: got %v, %v", got, err)
	}
	if n := f.lists.Load(); n != 1 {
		t.Errorf("the list was downloaded %d times", n)
	}
}

// Products are missing in an old list, so searches wait for the new one. The old one is
// used if the new one cannot be had.
func TestAnOldListIsReplaced(t *testing.T) {
	f, dir := &fakeSite{}, t.TempDir()
	old := sample()
	old.made = time.Now().Add(-maxAge - time.Hour)
	if err := old.save(dir); err != nil {
		t.Fatal(err)
	}
	f.broken.Store(true)
	c := connector(t, f, dir)
	if _, err := c.Search(context.Background(), shop.Query{Name: "Lexar"}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("while the new list is fetched: %v", err)
	}
	c.settle()
	for range 2 {
		if x, err := c.current(); err != nil || x.paths != old.paths {
			t.Fatalf("got %v", err)
		}
	}
	if n := f.lists.Load(); n != 1 {
		t.Errorf("a failed download was repeated at once: %d", n)
	}

	f.broken.Store(false)
	c.mu.Lock()
	c.retryAt = time.Time{}
	c.mu.Unlock()
	c.Prepare()
	c.settle()
	if x, err := c.current(); err != nil || strings.Count(x.paths, "\n") != len(links)+fewest {
		t.Errorf("the new list was not taken into use: %v", err)
	}
}

// The missing page is the list, so it must not look as if the product is not there.
func TestAFailedDownloadIsExplained(t *testing.T) {
	f := &fakeSite{}
	f.broken.Store(true)
	c := connector(t, f, t.TempDir())
	c.Prepare()
	c.settle()
	_, err := c.Search(context.Background(), shop.Query{Name: "Lexar"})
	if !errors.Is(err, ErrNotReady) || errors.Is(err, shop.ErrNotFound) || !strings.Contains(err.Error(), "404") {
		t.Errorf("got %v", err)
	}

	busy := New(fetchtest.New(t, fetchtest.Shops{"www.power.dk": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7200")
		w.WriteHeader(http.StatusTooManyRequests)
	})}), t.TempDir())
	busy.Prepare()
	busy.settle()
	var pause *fetch.BackoffError
	if _, err := busy.Search(context.Background(), shop.Query{Name: "Lexar"}); !errors.As(err, &pause) || !busy.retryAt.Equal(pause.Until) {
		t.Errorf("got %v, next attempt %v", err, busy.retryAt)
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	x := sample()
	if err := x.save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := load(dir)
	if err != nil || got.paths != x.paths || got.made.Unix() != x.made.Unix() {
		t.Errorf("got %v, %v", got, err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("files left behind: %v", files)
	}
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := load(dir); err == nil {
		t.Error("a broken file was accepted")
	}
}

func TestIndexSearch(t *testing.T) {
	x := sample()
	for _, c := range []struct {
		why  string
		q    shop.Query
		want []string
	}{
		{"by name", shop.Query{Brand: "Lexar", Name: "Lexar High-Endurance microSDXC 128GB"}, []string{"4302396"}},
		{"another brand", shop.Query{Brand: "SANDISK", MPN: "SDSQQNR-128G-GN6IA", Name: "SANDISK High Endurance microSD/SD - 100MB/s - 128GB"}, nil},
		{"by part number", shop.Query{Brand: "Seagate", MPN: "ST8000NT001", Name: "Harddisk"}, []string{"4541934"}},
		{"another part number", shop.Query{Brand: "Seagate", MPN: "ST8000VN002", Name: "Seagate IronWolf 8TB ST8000VN002"}, nil},
		{"the part number is not in the link", shop.Query{Brand: "Sony", MPN: "WH1000XM5B.CE7", Name: "Sony WH-1000XM5 - Hovedtelefoner med mikrofon - Sort"}, []string{"1000001"}},
		{"3,5 m is 35m in a link", shop.Query{Name: "Star Trading Basic lampeledning E14 3,5 m hvid"}, []string{"100050"}},
		{"links have no accents", shop.Query{Brand: "Kärcher", MPN: "1.512-630.0", Name: "Kärcher Damprenser SC 4 EasyFix - Damprenser"}, []string{"3448465"}},
		{"nothing to go by", shop.Query{Brand: "Sony"}, nil},
	} {
		var got []string
		for _, r := range x.search(c.q) {
			got = append(got, r.ID)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.why, got, c.want)
		}
	}
}

func TestSlug(t *testing.T) {
	for name, want := range map[string]string{
		"Lexar High-Endurance MicroSDXC-hukommelseskort, 128 GB": "lexar-high-endurance-microsdxc-hukommelseskort-128-gb",
		"Rød kabel, 3,5 m":       "roed-kabel-35-m",
		"De'Longhi ECAM22.110.B": "delonghi-ecam22110b",
	} {
		if got := slug(name); got != want {
			t.Errorf("%q: got %q", name, got)
		}
	}
}
