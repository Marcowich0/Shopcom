package lookup

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

var ironWolf = shop.Query{EAN: "0763649079409", Brand: "Seagate", MPN: "ST8000VN002", Name: "Seagate IronWolf - 8TB - Harddisk - ST8000VN002"}

func TestQueries(t *testing.T) {
	for _, c := range []struct {
		q    shop.Query
		want []Query
	}{
		{ironWolf, []Query{{ByBarcode, "0763649079409"}, {ByMPN, "ST8000VN002"}, {ByName, "Seagate IronWolf 8TB Harddisk"}}},
		// A UPC-A gets the zero that shops store, and a shop's own barcode is left out.
		{shop.Query{EAN: "619659173104"}, []Query{{ByBarcode, "0619659173104"}}},
		{shop.Query{EAN: "2030885600055", Brand: "Mean Well", MPN: "UHP-350-24"}, []Query{{ByMPN, "UHP-350-24"}}},
		{shop.Query{Brand: "HP", MPN: "305XL"}, []Query{{ByMPN, "HP 305XL"}}},
		{shop.Query{MPN: "N/A"}, nil},
		{shop.Query{}, nil},
	} {
		if got := Queries(c.q); !slices.Equal(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.q, got, c.want)
		}
	}
}

func TestNameQuery(t *testing.T) {
	for _, c := range []struct{ brand, mpn, name, want string }{
		{"SANDISK", "SDSQQNR-128G-GN6IA", "SANDISK High Endurance microSD/SD - 100MB/s - 128GB", "SANDISK High Endurance microSD 128GB"},
		{"SanDisk", "SDSQQNR-128G-GN6IA", "SanDisk SDSQQNR-128G-GN6IA microSDXC-kort 128 GB High Endurance V30 + adapter", "SanDisk microSDXC-kort 128GB High"},
		{"Seagate", "", "IRONWOLF 8TB NAS 3.5IN 5400RPM 6GB/S SATA 256MB", "Seagate IRONWOLF 8TB NAS"},
		{"Sony", "", "Sony PlayStation 5 (Slim)", "Sony PlayStation 5"},
		{"", "", " - ", ""},
	} {
		if got := NameQuery(shop.Query{Brand: c.brand, MPN: c.mpn, Name: c.name}); got != c.want {
			t.Errorf("%q: got %q, want %q", c.name, got, c.want)
		}
	}
}

// fake is a shop with fixed results, which notes what it is asked for.
type fake struct {
	results map[string][]Candidate
	pages   map[string]shop.Product
	fail    map[string]error
	asked   []string
	read    []string
}

func (f *fake) find(q shop.Query) ([]shop.Product, error) {
	return Find(context.Background(), q, Queries(q), Shop{
		List: func(_ context.Context, text string) ([]Candidate, error) {
			f.asked = append(f.asked, text)
			return f.results[text], f.fail[text]
		},
		Read: func(_ context.Context, c Candidate) (shop.Product, error) {
			f.read = append(f.read, c.ID)
			return f.pages[c.ID], f.fail[c.ID]
		},
	})
}

func TestFindStopsAtTheSameProduct(t *testing.T) {
	f := &fake{
		results: map[string][]Candidate{"0763649079409": {{ID: "1", Name: "Another name"}, {ID: "2", Name: "Another name"}}},
		pages: map[string]shop.Product{
			"1": {Name: "Hard drive 8 TB", EAN: "0763649079409"},
		},
	}
	got, err := f.find(ironWolf)
	if err != nil || len(got) != 1 || !slices.Equal(f.read, []string{"1"}) || len(f.asked) != 1 {
		t.Errorf("got %v, %v; asked %q, read %q", got, err, f.asked, f.read)
	}
}

// Some shops list a product twice. The one in stock is wanted, and unrelated results are
// not read to look for it.
func TestFindPrefersOneInStock(t *testing.T) {
	listed := func(stock shop.Stock) shop.Product {
		return shop.Product{Name: "Hard drive 8 TB", EAN: "0763649079409", MPN: "ST8000VN002", Stock: stock}
	}
	f := &fake{
		results: map[string][]Candidate{"0763649079409": {{ID: "1", MPN: "ST8000VN002"}, {ID: "other", MPN: "WD80EFZZ"}, {ID: "2"}}},
		pages:   map[string]shop.Product{"1": listed(shop.StockOut), "2": listed(shop.StockIn)},
	}
	got, err := f.find(ironWolf)
	if err != nil || len(got) != 1 || got[0].Stock != shop.StockIn || !slices.Equal(f.read, []string{"1", "2"}) {
		t.Errorf("got %+v, %v; read %q", got, err, f.read)
	}

	// Sold out everywhere, or the second page fails: the first is still the product.
	down := errors.New("down")
	for _, fail := range []error{nil, down} {
		f.pages["2"], f.fail = listed(shop.StockOut), map[string]error{"2": fail}
		f.asked = nil
		got, err = f.find(ironWolf)
		if !errors.Is(err, fail) || len(got) != 1 || got[0].Stock != shop.StockOut || len(f.asked) != 1 {
			t.Errorf("got %+v, %v; asked %q", got, err, f.asked)
		}
	}
}

func TestFindReadsTheRightPartNumberFirst(t *testing.T) {
	f := &fake{
		fail: map[string]error{"0763649079409": shop.ErrNotFound},
		results: map[string][]Candidate{"ST8000VN002": {
			{ID: "noise", Name: "Garden hose"},
			{ID: "sibling", Name: "Seagate IronWolf 8TB", MPN: "ST8000VN0022"},
			{ID: "unknown", Name: "Seagate IronWolf 8TB"},
			{ID: "right", Name: "IronWolf", MPN: "st8000vn002"},
		}},
		pages: map[string]shop.Product{"right": {Name: "IronWolf", Brand: "Seagate", MPN: "ST8000VN002"}},
	}
	got, err := f.find(ironWolf)
	if err != nil || len(got) != 1 || !slices.Equal(f.read, []string{"right"}) {
		t.Errorf("got %v, %v; read %q", got, err, f.read)
	}
}

func TestFindReadsFewPages(t *testing.T) {
	f := &fake{results: map[string][]Candidate{}, pages: map[string]shop.Product{}}
	for _, id := range []string{"1", "2", "3", "4", "5", "6"} {
		f.results["ST8000VN002"] = append(f.results["ST8000VN002"], Candidate{ID: id, Name: "Seagate IronWolf 8TB"})
		f.pages[id] = shop.Product{Name: "Seagate IronWolf 8TB", Brand: "Seagate"}
	}
	f.results["Seagate IronWolf 8TB Harddisk"] = f.results["ST8000VN002"]
	got, err := f.find(ironWolf)
	if err != nil || len(got) != maxReads || len(f.read) != maxReads {
		t.Errorf("got %d products, %v; read %q", len(got), err, f.read)
	}
}

// The name is searched for if nothing else helped, and pages without a product are
// passed over.
func TestFindByName(t *testing.T) {
	f := &fake{
		results: map[string][]Candidate{"Seagate IronWolf 8TB Harddisk": {{ID: "gone", Name: "Seagate IronWolf 8TB"}, {ID: "page", Name: "Seagate IronWolf 8TB"}, {ID: "far", Name: "Seagate IronWolf 8TB"}}},
		pages: map[string]shop.Product{
			"page": {Name: "Seagate IronWolf 8TB", Brand: "Seagate"},
			"far":  {Name: "Seagate IronWolf 8TB", Brand: "Seagate", MPN: "ST8000VN0022"},
		},
		fail: map[string]error{"gone": shop.ErrNotFound},
	}
	got, err := f.find(ironWolf)
	if err != nil || len(got) != 1 || len(f.asked) != 3 || len(f.read) != 3 {
		t.Errorf("got %v, %v; asked %q, read %q", got, err, f.asked, f.read)
	}
}

func TestFindKeepsWhatItHasWhenTheShopFails(t *testing.T) {
	down := errors.New("down")
	f := &fake{
		results: map[string][]Candidate{"ST8000VN002": {{ID: "1", Name: "Seagate IronWolf 8TB"}, {ID: "2", Name: "Seagate IronWolf 8TB"}}},
		pages:   map[string]shop.Product{"1": {Name: "Seagate IronWolf 8TB", Brand: "Seagate"}},
		fail:    map[string]error{"2": down},
	}
	if got, err := f.find(ironWolf); len(got) != 1 || !errors.Is(err, down) {
		t.Errorf("got %v, %v", got, err)
	}
	f = &fake{fail: map[string]error{"0763649079409": down}}
	if got, err := f.find(ironWolf); len(got) != 0 || !errors.Is(err, down) || len(f.asked) != 1 {
		t.Errorf("got %v, %v after %q", got, err, f.asked)
	}
}
