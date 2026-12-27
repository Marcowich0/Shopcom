package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/currency"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/parcel"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// fakeShop is a shop whose pages are products in memory.
type fakeShop struct {
	id    string
	group shop.Group
	hosts []string

	mu       sync.Mutex
	pages    map[string]shop.Product
	errs     map[string]error // by link, returned with the page if there is one
	reads    map[string]int
	reading  map[string]chan struct{} // reading a link here sends on it, and then waits for it
	searches []shop.Query
	results  func(shop.Query) ([]shop.Product, error)
	gate     chan struct{} // if set, a search waits for it
}

func (f *fakeShop) ID() string        { return f.id }
func (f *fakeShop) Name() string      { return strings.ToUpper(f.id[:1]) + f.id[1:] }
func (f *fakeShop) Group() shop.Group { return f.group }
func (f *fakeShop) Handles(u *url.URL) bool {
	for _, h := range f.hosts {
		if h == u.Hostname() {
			return true
		}
	}
	return len(f.hosts) == 0
}

func (f *fakeShop) Read(ctx context.Context, u *url.URL) (shop.Product, error) {
	f.mu.Lock()
	f.reads[u.String()]++
	p, ok := f.pages[u.String()]
	err := f.errs[u.String()]
	hold := f.reading[u.String()]
	f.mu.Unlock()
	if !ok && err == nil {
		err = shop.ErrNotFound
	}
	if hold != nil {
		hold <- struct{}{}
		select {
		case <-hold:
		case <-ctx.Done():
			return shop.Product{}, ctx.Err()
		}
	}
	return p, err
}

// hold makes reading a link take until something is received from the channel and sent
// back. A nil channel ends that.
func (f *fakeShop) hold(link string, c chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reading = map[string]chan struct{}{link: c}
}

// finds sets what every search returns.
func (f *fakeShop) finds(products ...shop.Product) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results = func(shop.Query) ([]shop.Product, error) { return products, nil }
}

// put sets what a link shows.
func (f *fakeShop) put(p shop.Product) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages[p.URL] = p
	delete(f.errs, p.URL)
}

func (f *fakeShop) fail(link string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[link] = err
}

func (f *fakeShop) readCount(link string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[link]
}

func (f *fakeShop) queries() []shop.Query {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]shop.Query(nil), f.searches...)
}

// searching makes a fakeShop that can search. Without results, it finds the pages that
// have the barcode or part number asked for.
type searching struct{ *fakeShop }

func (s searching) Search(ctx context.Context, q shop.Query) ([]shop.Product, error) {
	s.mu.Lock()
	s.searches = append(s.searches, q)
	results, gate := s.results, s.gate
	s.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if results != nil {
		return results(q)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []shop.Product
	for _, p := range s.pages {
		if q.EAN != "" && strings.TrimLeft(p.EAN, "0") == strings.TrimLeft(q.EAN, "0") || q.MPN != "" && strings.EqualFold(p.MPN, q.MPN) {
			out = append(out, p)
		}
	}
	return out, nil
}

func newShop(id string, group shop.Group, hosts ...string) *fakeShop {
	return &fakeShop{id: id, group: group, hosts: hosts, pages: map[string]shop.Product{}, errs: map[string]error{}, reads: map[string]int{}}
}

// world is an app with fake shops around it.
type world struct {
	t *testing.T
	*App
	dir                                                    string
	proshop, computersalg, power, farnell, bambu, ali, any *fakeShop

	mu       sync.Mutex
	clock    time.Time
	pictures map[string][]byte
	fetched  map[string]int
	rates    func() (currency.Rates, error)
	readMail parcel.Reader // the next start uses it
}

var goodRates = currency.Rates{Date: "2026-12-24", PerEUR: map[string]string{"DKK": "7.4604", "USD": "1.1032"}}

func newWorld(t *testing.T) *world {
	w := &world{
		t: t, dir: t.TempDir(), clock: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC),
		proshop:      newShop("proshop", shop.GroupCompare, "www.proshop.dk"),
		computersalg: newShop("computersalg", shop.GroupCompare, "www.computersalg.dk", "www.csmegastore.dk"),
		power:        newShop("power", shop.GroupCompare, "www.power.dk"),
		farnell:      newShop("farnell", shop.GroupCompare, "dk.farnell.com"),
		bambu:        newShop("bambulab", shop.GroupBambuLab, "eu.store.bambulab.com"),
		ali:          newShop("aliexpress", shop.GroupAliExpress, "www.aliexpress.com"),
		any:          newShop(generic.ID, shop.GroupCompare),
		pictures:     map[string][]byte{}, fetched: map[string]int{},
		rates: func() (currency.Rates, error) { return goodRates, nil },
	}
	w.start()
	t.Cleanup(func() { w.stopApp() })
	return w
}

func (w *world) start() {
	w.t.Helper()
	db, err := store.Open(w.t.Context(), w.dir)
	if err != nil {
		w.t.Fatal(err)
	}
	w.App = New(Options{
		Store: db, Log: slog.New(slog.DiscardHandler), Version: "test", Now: w.now, Tick: 5 * time.Millisecond,
		Internet: Internet{
			Shops: shop.NewRegistry(searching{w.proshop}, searching{w.computersalg}, searching{w.power}, w.bambu, w.ali, searching{w.farnell}, w.any),
			Get:   w.get,
			Rates: func(context.Context) (currency.Rates, error) {
				w.mu.Lock()
				defer w.mu.Unlock()
				return w.rates()
			},
			Shipping: map[string]shop.ShippingRule{
				"computersalg": {Fee: shop.Money{Minor: 4900, Currency: "DKK"}, FreeFrom: &shop.Money{Minor: 40000, Currency: "DKK"}},
				"bambulab":     {Fee: shop.Money{Minor: 1000, Currency: "EUR"}, Unconfirmed: true},
			},
			Keys:     map[string]string{"farnell": "farnell"},
			ReadMail: w.readMail,
		},
	})
	if err := w.App.Start(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) stopApp() {
	w.App.Close()
	if err := w.Store.Close(); err != nil {
		w.t.Error(err)
	}
}

// restart stops the app and starts it again on the same data.
func (w *world) restart() {
	w.t.Helper()
	w.stopApp()
	w.start()
}

func (w *world) now() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.clock
}

func (w *world) pass(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.clock = w.clock.Add(d)
}

func (w *world) get(_ context.Context, link string, _ ...fetch.Option) (*fetch.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fetched[link]++
	b, ok := w.pictures[link]
	if !ok {
		return nil, shop.ErrNotFound
	}
	return &fetch.Response{Status: http.StatusOK, Header: http.Header{}, Body: b}, nil
}

// until waits for background work to make ok true.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("this did not happen: %s", what)
}

func (w *world) item(id int64) Item {
	w.t.Helper()
	i, err := w.Item(w.t.Context(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return i
}

// settled waits until the searches for an item are over.
func (w *world) settled(id int64) Item {
	w.t.Helper()
	until(w.t, "the search ends", func() bool { return w.item(id).Status != statusSearching })
	return w.item(id)
}

// add puts a link on the list and waits for the search.
func (w *world) add(link string) Item {
	w.t.Helper()
	i, _, err := w.Add(w.t.Context(), NewItem{URL: link})
	if err != nil {
		w.t.Fatal(err)
	}
	return w.settled(i.ID)
}

func (w *world) refreshed() {
	w.t.Helper()
	until(w.t, "the refresh ends", func() bool { return !w.Refreshing().Running })
}

func (w *world) refreshAll() {
	w.t.Helper()
	w.pass(time.Minute)
	if _, err := w.RefreshAll(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	w.refreshed()
}

func (w *world) plan() PlanGroup {
	w.t.Helper()
	p, err := w.Plan(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	return p.Groups[0]
}

// asOrder is the order that the web app sends for one in the plan.
func asOrder(g PlanGroup, o PlanOrder) Order {
	out := Order{ShopID: o.ShopID, Buyer: g.Buyer, Group: g.Group, ShippingDKK: o.ShippingDKK}
	for _, l := range o.Lines {
		out.Lines = append(out.Lines, OrderLine{l.ItemID, l.OfferID, l.Quantity, l.UnitDKK})
	}
	return out
}

func (w *world) change(offerID int64, c OfferChange) Item {
	w.t.Helper()
	i, err := w.ChangeOffer(w.t.Context(), offerID, c)
	if err != nil {
		w.t.Fatal(err)
	}
	return i
}

func (w *world) choose(itemID int64, variantID string) Item {
	w.t.Helper()
	if _, err := w.ChooseVariant(w.t.Context(), itemID, variantID); err != nil {
		w.t.Fatal(err)
	}
	return w.settled(itemID)
}

// at returns the offer of i at a shop.
func at(t *testing.T, i Item, shopID string) Offer {
	t.Helper()
	for _, o := range i.Offers {
		if o.ShopID == shopID {
			return o
		}
	}
	t.Fatalf("no offer at %s in %s", shopID, describeItem(i))
	return Offer{}
}

func searched(i Item) map[string]string {
	out := map[string]string{}
	for _, s := range i.SearchedShops {
		out[s.ShopID] = s.Result
	}
	return out
}

func describeItem(i Item) string {
	s := fmt.Sprintf("%q %s ean=%v mpn=%v searched=%v", i.Name, i.Status, value(i.EAN), value(i.MPN), searched(i))
	for _, o := range i.Offers {
		s += fmt.Sprintf("\n  %s %s price=%v stock=%s reason=%v error=%v", o.ShopID, o.State, value(o.PriceDKK), o.Stock, value(o.MatchReason), value(o.Error))
	}
	return s
}

func value[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func dkk(minor int64) *shop.Money { return &shop.Money{Minor: minor, Currency: "DKK"} }

func eur(minor int64) *shop.Money { return &shop.Money{Minor: minor, Currency: "EUR"} }

func ptr[T any](v T) *T { return &v }

// code returns the code of an *Error.
func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return fmt.Sprint(err)
}
