package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/parcel"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func update(t *testing.T, s *Store, fn func(tx *Tx) error) {
	t.Helper()
	if err := s.Update(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

func view(t *testing.T, s *Store, fn func(tx *Tx) error) {
	t.Helper()
	if err := s.View(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

var day = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func newItem(name string) Item {
	return Item{Status: Active, Name: name, Priority: "now", Quantity: 1, Group: shop.GroupCompare, CreatedAt: day, Buyer: Personal}
}

func TestOnlyTheOwnerCanReadTheFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := open(t, dir)
	update(t, s, func(tx *Tx) error { return tx.SetSetting("a", "b") })
	files, err := os.ReadDir(dir)
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		info, err := f.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", f.Name(), info.Mode())
		}
	}
}

func TestMigrations(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	update(t, s, func(tx *Tx) error { return tx.SetSetting("a", "kept") })
	s.Close()

	s = open(t, dir)
	view(t, s, func(tx *Tx) error {
		if v, err := tx.Setting("a"); v != "kept" || err != nil {
			t.Errorf("after opening again: %q, %v", v, err)
		}
		return nil
	})

	// A step that fails changes nothing, and is tried again next time.
	more := append(migrations[:len(migrations):len(migrations)], `CREATE TABLE extra (x); INSERT INTO nowhere VALUES (1)`)
	if err := migrate(t.Context(), s.db, more); err == nil {
		t.Fatal("a broken migration worked")
	}
	var n, version int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE name = 'extra'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a broken migration left a table behind (%v)", err)
	}
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != len(migrations) {
		t.Errorf("version %d, %v", version, err)
	}

	if _, err := s.db.Exec(`PRAGMA user_version = 999`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "newer Shopcom") {
		t.Errorf("a database from the future: %v", err)
	}
}

func TestItemsFromBeforeProjectsArePersonal(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrate(t.Context(), db, migrations[:1]); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO items (status, name, variant, brand, ean, mpn, notes, priority, quantity, grp, needs_choice, created_at)
		VALUES ('active', 'On the list', '', '', '', '', '', 'now', 1, 'compare', 0, 1), ('purchased', 'Bought', '', '', '', '', '', 'now', 1, 'compare', 0, 1);
		INSERT INTO purchases (shop_id, shop_name, at, shipping) VALUES ('a', 'A', 1, 0);
		INSERT INTO purchase_lines (purchase_id, pos, item_id, offer_id, name, variant, url, quantity, unit_price) VALUES (1, 0, 2, 1, 'Bought', '', '', 1, 100)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), db, migrations); err != nil {
		t.Fatal(err)
	}
	view(t, &Store{db: db}, func(tx *Tx) error {
		items, err := tx.ActiveItems()
		if len(items) != 1 || items[0].Buyer != Personal || items[0].ProjectID != 0 {
			t.Errorf("items: %+v", items)
		}
		ps, err2 := tx.Purchases()
		if len(ps) != 1 || ps[0].Buyer != Personal || ps[0].Lines[0].ProjectID != 0 {
			t.Errorf("purchases: %+v", ps)
		}
		return errors.Join(err, err2)
	})
}

func TestOfferKeepsEveryField(t *testing.T) {
	s := open(t, t.TempDir())
	manual, shipping := int64(12300), int64(0)
	want := Offer{
		ShopID: "a", ShopName: "Shop A", URL: "https://a.example/1", Link: "https://a.example/1?x=1", Name: "Thing", Brand: "Brand",
		EAN: "0619659173104", MPN: "M-1", Variant: "Red", VariantID: "r", State: Accepted, Source: FromLink, MatchReason: "why",
		Price: &shop.Money{Minor: 2100, Currency: "EUR"}, VATIncluded: true, VATConverted: true, Listed: &shop.Money{Minor: 1999, Currency: "EUR"},
		QuantityPrices: []shop.QuantityPrice{{From: 4, Price: shop.Money{Minor: 1900, Currency: "EUR"}}}, PriceAt: day, PriceDeclined: true, ManualPrice: &manual,
		ManualAt: day.Add(time.Hour), Stock: shop.StockIn, ManualStock: true, Delivery: "1-2 days",
		Shipping: &shop.Money{Minor: 0, Currency: "DKK"}, ShippingUncertain: true, NoShippingRule: true, ManualShipping: &shipping, CheckedAt: day.Add(2 * time.Hour),
		Error: "no", ErrorCode: "blocked", CreatedAt: day,
	}
	update(t, s, func(tx *Tx) error {
		if err := tx.AddShop("a", "Shop A"); err != nil {
			return err
		}
		var err error
		if want.ItemID, err = tx.InsertItem(newItem("Thing")); err != nil {
			return err
		}
		if want.ImageID, err = tx.ImageFor("https://a.example/1.jpg"); err != nil {
			return err
		}
		want.ID, err = tx.InsertOffer(want)
		return err
	})
	compare := func() {
		t.Helper()
		view(t, s, func(tx *Tx) error {
			got, err := tx.ActiveOffer(want.ID)
			if a, b := show(got), show(want); a != b {
				t.Errorf("got  %s\nwant %s", a, b)
			}
			return err
		})
	}
	compare()
	want.Price, want.Shipping, want.ManualPrice, want.ManualAt, want.ManualShipping = nil, nil, nil, time.Time{}, nil
	want.VATIncluded, want.VATConverted, want.Listed, want.QuantityPrices = false, false, nil, nil
	want.ShippingUncertain, want.NoShippingRule, want.State, want.ImageID = false, false, Rejected, 0
	update(t, s, func(tx *Tx) error { return tx.UpdateOffer(want) })
	compare()
}

func show(v any) string {
	b, err := json.MarshalIndent(v, "", " ") // which follows pointers
	return fmt.Sprint(string(b), err)
}

func TestItemAndVariantsKeepEveryField(t *testing.T) {
	s := open(t, t.TempDir())
	want := newItem("Filament")
	want.Variant, want.Brand, want.EAN, want.MPN, want.Notes = "Black", "Brand", "0619659173104", "M-1", "for the frame"
	want.Buyer = Company
	want.NeedsChoice, want.BrandOffer, want.EANOffer, want.MPNOffer = true, 1, 2, 3
	eur := func(minor int64) *shop.Money { return &shop.Money{Minor: minor, Currency: "EUR"} }
	variants := []Variant{
		{ID: "1", Name: "Black", URL: "https://a.example/1?id=1", OfferID: 4, ReadAt: day, Price: eur(2100), VATIncluded: true, VATConverted: true,
			Listed: eur(1999), QuantityPrices: []shop.QuantityPrice{{From: 4, Price: *eur(1900)}}, Stock: shop.StockIn, EAN: "1", MPN: "2"},
		{ID: "2", Name: "White", OfferID: 4, ReadAt: day, Stock: shop.StockUnknown},
	}
	update(t, s, func(tx *Tx) (err error) {
		if want.ProjectID, err = tx.AddProject(Project{Name: "Printer", CreatedAt: day}); err != nil {
			return err
		}
		if want.ID, err = tx.InsertItem(want); err != nil {
			return err
		}
		if err = tx.SetVariants(want.ID, variants); err != nil {
			return err
		}
		// Changing nothing keeps everything too.
		return tx.UpdateItem(want)
	})
	view(t, s, func(tx *Tx) error {
		got, err := tx.ActiveItem(want.ID)
		if a, b := show(got), show(want); a != b {
			t.Errorf("got  %s\nwant %s", a, b)
		}
		list, err2 := tx.Variants(want.ID)
		if a, b := show(list), show(variants); a != b {
			t.Errorf("got  %s\nwant %s", a, b)
		}
		return errors.Join(err, err2)
	})
}

func TestUpdateIsAllOrNothing(t *testing.T) {
	s := open(t, t.TempDir())
	stop := errors.New("stop")
	err := s.Update(t.Context(), func(tx *Tx) error {
		if _, err := tx.InsertItem(newItem("Half")); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	view(t, s, func(tx *Tx) error {
		items, err := tx.ActiveItems()
		if len(items) != 0 {
			t.Errorf("left behind: %v", items)
		}
		return err
	})
}

func TestUpdatesTakeTurns(t *testing.T) {
	s := open(t, t.TempDir())
	var id int64
	update(t, s, func(tx *Tx) (err error) {
		id, err = tx.InsertItem(newItem("Counter"))
		return err
	})
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			err := s.Update(context.Background(), func(tx *Tx) error {
				i, err := tx.ActiveItem(id)
				if err != nil {
					return err
				}
				i.Quantity++
				return tx.UpdateItem(i)
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	view(t, s, func(tx *Tx) error {
		i, err := tx.ActiveItem(id)
		if i.Quantity != 21 {
			t.Errorf("quantity %d, so an update was lost", i.Quantity)
		}
		return err
	})
}

func TestPurchaseAndUndoAfterRestart(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	var item, purchase int64
	update(t, s, func(tx *Tx) (err error) {
		i := newItem("Drive")
		i.Quantity, i.Priority, i.Notes = 3, "later", "for the server"
		if item, err = tx.InsertItem(i); err != nil {
			return err
		}
		purchase, err = tx.AddPurchase(Purchase{ShopID: "a", ShopName: "A", At: day, Shipping: 4500,
			Lines: []PurchaseLine{{ItemID: item, OfferID: 7, Name: "Drive", Variant: "8 TB", Quantity: 3, UnitPrice: 100}}})
		return err
	})
	err := s.Update(t.Context(), func(tx *Tx) error {
		_, err := tx.AddPurchase(Purchase{At: day, Lines: []PurchaseLine{{ItemID: item}}})
		return err
	})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("buying the same item twice: %v", err)
	}
	s.Close()

	s = open(t, dir)
	view(t, s, func(tx *Tx) error {
		ps, err := tx.Purchases()
		if len(ps) != 1 || len(ps[0].Lines) != 1 || ps[0].Lines[0].UnitPrice != 100 || ps[0].Lines[0].Variant != "8 TB" {
			t.Errorf("history: %+v", ps)
		}
		return err
	})
	update(t, s, func(tx *Tx) error {
		items, err := tx.UndoPurchase(purchase)
		if len(items) != 1 || items[0] != item {
			t.Errorf("undone: %v", items)
		}
		return err
	})
	view(t, s, func(tx *Tx) error {
		i, err := tx.ActiveItem(item)
		if i.Quantity != 3 || i.Priority != "later" || i.Notes != "for the server" {
			t.Errorf("came back as %+v", i)
		}
		return err
	})
	err = s.Update(t.Context(), func(tx *Tx) error {
		_, err := tx.UndoPurchase(purchase)
		return err
	})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("undoing twice: %v", err)
	}
}

func TestSearchAskedForAgainIsNotFinished(t *testing.T) {
	s := open(t, t.TempDir())
	update(t, s, func(tx *Tx) error {
		id, err := tx.InsertItem(newItem("Thing"))
		if err != nil {
			return err
		}
		if err := errors.Join(tx.AddShop("a", "A"), tx.QueueSearch(id, "a")); err != nil {
			return err
		}
		first, err := tx.ActiveSearch(id, "a")
		if err != nil {
			return err
		}
		if err := tx.QueueSearch(id, "a"); err != nil {
			return err
		}
		first.State = None
		if done, err := tx.FinishSearch(first); done || err != nil {
			t.Errorf("an old search finished a newer one: %v, %v", done, err)
		}
		second, err := tx.ActiveSearch(id, "a")
		if err != nil {
			return err
		}
		if second.State != Searching {
			t.Errorf("state %s", second.State)
		}
		second.State = None
		if done, err := tx.FinishSearch(second); !done || err != nil {
			t.Errorf("the newest search did not finish: %v, %v", done, err)
		}
		return nil
	})
}

func TestPricePointsOnlyWhenThePriceChanges(t *testing.T) {
	s := open(t, t.TempDir())
	update(t, s, func(tx *Tx) error {
		id, err := tx.InsertItem(newItem("Thing"))
		if err != nil {
			return err
		}
		p := PricePoint{ItemID: id, OfferID: 1, ShopID: "a", At: day, Price: shop.Money{Minor: 1000, Currency: "EUR"}, VATIncluded: true, DKK: 7460}
		for n, change := range []func(){
			func() {},
			func() { p.DKK = 7461 }, // only the exchange rate
			func() { p.Price.Minor = 900 },
			func() { p.Price.Minor = 1000 },
			func() { p.VATIncluded = false },
		} {
			p.At = day.Add(time.Duration(n) * 24 * time.Hour)
			change()
			if err := tx.AddPricePoint(p); err != nil {
				return err
			}
		}
		points, err := tx.PricePoints(id)
		if len(points) != 4 {
			t.Errorf("%d points: %+v", len(points), points)
		}
		return err
	})
}

func TestDeletingAnItemTakesEverythingWithIt(t *testing.T) {
	s := open(t, t.TempDir())
	update(t, s, func(tx *Tx) error {
		image, err := tx.ImageFor("https://a.example/1.jpg")
		if err != nil {
			return err
		}
		i := newItem("Thing")
		i.ImageID = image
		if i.ID, err = tx.InsertItem(i); err != nil {
			return err
		}
		o := Offer{ItemID: i.ID, ShopID: "a", URL: "https://a.example/1", State: Suggested, Source: FromSearch, CreatedAt: day}
		if err := tx.AddShop("a", "A"); err != nil {
			return err
		}
		if o.ID, err = tx.InsertOffer(o); err != nil {
			return err
		}
		return errors.Join(
			tx.SetAnswer(o, false), tx.QueueSearch(i.ID, "a"), tx.SetVariants(i.ID, []Variant{{ID: "x", Name: "X", ReadAt: day}, {ID: "x", Name: "X again", ReadAt: day}}),
			tx.AddPricePoint(PricePoint{ItemID: i.ID, OfferID: o.ID, At: day, Price: shop.Money{Minor: 1, Currency: "DKK"}, DKK: 1}),
			tx.DeleteUnusedImages(), // still in use
			tx.DeleteItem(i.ID), tx.DeleteUnusedImages(),
		)
	})
	for _, table := range []string{"items", "offers", "answers", "searches", "variants", "price_points", "images"} {
		var n int
		if err := s.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s still has %d rows (%v)", table, n, err)
		}
	}
	var broken sql.NullString
	if err := s.db.QueryRow(`PRAGMA foreign_key_check`).Scan(&broken); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("foreign keys: %v, %v", broken, err)
	}
}

func TestImages(t *testing.T) {
	s := open(t, t.TempDir())
	update(t, s, func(tx *Tx) error {
		a, err := tx.ImageFor("https://a.example/1.jpg")
		if err != nil {
			return err
		}
		if b, err := tx.ImageFor("https://a.example/1.jpg"); b != a || err != nil {
			t.Errorf("the same picture got ID %d and %d (%v)", a, b, err)
		}
		if err := tx.FailImage(a, day); err != nil {
			return err
		}
		if failed, err := tx.FailedImages(); !failed[a] || err != nil {
			t.Errorf("failed: %v, %v", failed, err)
		}
		if err := errors.Join(tx.RetryImages(day.Add(time.Hour)), tx.SaveImage(a, "image/png", []byte("x"))); err != nil {
			return err
		}
		if err := tx.FailImage(a, day); err != nil {
			return err
		}
		img, err := tx.Image(a)
		if string(img.Data) != "x" || !img.FailedAt.IsZero() {
			t.Errorf("a stored picture was lost: %+v", img)
		}
		return err
	})
}

func TestMailsAndParcelsKeepEveryField(t *testing.T) {
	s := open(t, t.TempDir())
	m := Mail{Key: "k", From: "a", Subject: "b", SentAt: day, ReceivedAt: day.Add(time.Hour), Text: "c", Links: []string{"https://a.example"}, Cut: true, State: MailWaiting,
		Summary: "d", Error: "e", Tries: 2, RetryAt: day.Add(2 * time.Hour)}
	p := Parcel{Shop: "a", Contents: "b", OrderNumber: "c", Carrier: "d", TrackingNumber: "e", TrackingURL: "f", Status: parcel.Ready, StatusAt: day,
		ExpectedFrom: "g", ExpectedTo: "h", PickupPlace: "i", PickupCode: "j", PickupBy: "k", CreatedAt: day.Add(time.Hour)}
	e := ParcelEvent{At: day, Status: parcel.Shipped, Text: "a", Place: "b"}
	update(t, s, func(tx *Tx) error {
		if known, err := tx.AddMail(m); known || err != nil {
			t.Error(known, err)
		}
		if known, err := tx.AddMail(m); !known || err != nil {
			t.Error(known, err)
		}
		all, err := tx.Mails()
		if err != nil || len(all) != 1 {
			return errors.Join(err, errors.New("one mail"))
		}
		m.ID = all[0].ID
		if !reflect.DeepEqual(all[0], m) {
			t.Errorf("%+v\nis not\n%+v", all[0], m)
		}
		if p.ID, err = tx.AddParcel(p); err != nil {
			return err
		}
		if got, err := tx.Parcel(p.ID); got != p || err != nil {
			t.Errorf("%+v\nis not\n%+v (%v)", got, p, err)
		}
		p.Shop, p.PickupBy, p.Status = "z", "y", parcel.Delivered
		if err := tx.SetParcel(p); err != nil {
			return err
		}
		if got, err := tx.Parcel(p.ID); got != p || err != nil {
			t.Errorf("%+v\nis not\n%+v (%v)", got, p, err)
		}
		e.ParcelID, e.MailID = p.ID, m.ID
		return tx.AddParcelEvent(e)
	})
	update(t, s, func(tx *Tx) error {
		if err := tx.DeleteOldMails(day.Add(2 * time.Hour)); err != nil {
			return err
		}
		e.MailID = 0 // what happened outlives the mail
		if all, err := tx.ParcelEvents(); err != nil || len(all) != 1 || all[0] != e {
			t.Errorf("%+v, %v", all, err)
		}
		if err := tx.DeleteParcel(p.ID); err != nil {
			return err
		}
		if all, err := tx.ParcelEvents(); err != nil || len(all) != 0 {
			t.Errorf("%+v, %v", all, err)
		}
		return nil
	})
}
