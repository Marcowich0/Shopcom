package store

import (
	"errors"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// Item statuses.
const (
	Active    = "active"
	Purchased = "purchased"
)

// Who pays for an item.
const (
	Personal = "personal"
	Company  = "company"
)

// Item is something on the list, or bought.
type Item struct {
	ID                    int64
	Status                string
	Name, Brand, EAN, MPN string
	Variant               string // the one Marc wants, or ""
	Notes                 string
	ImageID               int64 // 0 is none
	Priority              string
	Quantity              int64
	Group                 shop.Group
	NeedsChoice           bool // Marc has to pick a variant first
	// The offer that the brand or code was learned from, or 0.
	BrandOffer, EANOffer, MPNOffer int64
	CreatedAt                      time.Time
	ProjectID                      int64 // 0 is none
	Buyer                          string
}

const itemColumns = `id, status, name, variant, brand, ean, mpn, notes, image_id, priority, quantity, grp, needs_choice, brand_offer, ean_offer, mpn_offer, created_at, project_id, buyer`

func scanItem(scan func(...any) error) (Item, error) {
	var i Item
	err := scan(&i.ID, &i.Status, &i.Name, &i.Variant, &i.Brand, &i.EAN, &i.MPN, &i.Notes, ref{&i.ImageID}, &i.Priority, &i.Quantity,
		&i.Group, &i.NeedsChoice, ref{&i.BrandOffer}, ref{&i.EANOffer}, ref{&i.MPNOffer}, ms{&i.CreatedAt}, ref{&i.ProjectID}, &i.Buyer)
	return i, err
}

// ActiveItems returns the items on the list, newest first.
func (t *Tx) ActiveItems() ([]Item, error) {
	return list(t, scanItem, `SELECT `+itemColumns+` FROM items WHERE status = 'active' ORDER BY created_at DESC, id DESC`)
}

// ActiveItem returns an item on the list.
func (t *Tx) ActiveItem(id int64) (Item, error) {
	return one(t, scanItem, `SELECT `+itemColumns+` FROM items WHERE status = 'active' AND id = ?`, id)
}

// InsertItem adds i and returns its ID.
func (t *Tx) InsertItem(i Item) (int64, error) {
	return t.insert(`INSERT INTO items (status, name, variant, brand, ean, mpn, notes, image_id, priority, quantity, grp, needs_choice,
		brand_offer, ean_offer, mpn_offer, created_at, project_id, buyer)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		i.Status, i.Name, i.Variant, i.Brand, i.EAN, i.MPN, i.Notes, refTo(i.ImageID), i.Priority, i.Quantity, i.Group, i.NeedsChoice,
		refTo(i.BrandOffer), refTo(i.EANOffer), refTo(i.MPNOffer), at(i.CreatedAt), refTo(i.ProjectID), i.Buyer)
}

// UpdateItem writes every field of i.
func (t *Tx) UpdateItem(i Item) error {
	return t.change(`UPDATE items SET status = ?, name = ?, variant = ?, brand = ?, ean = ?, mpn = ?, notes = ?, image_id = ?, priority = ?,
		quantity = ?, grp = ?, needs_choice = ?, brand_offer = ?, ean_offer = ?, mpn_offer = ?, project_id = ?, buyer = ? WHERE id = ?`,
		i.Status, i.Name, i.Variant, i.Brand, i.EAN, i.MPN, i.Notes, refTo(i.ImageID), i.Priority, i.Quantity, i.Group, i.NeedsChoice,
		refTo(i.BrandOffer), refTo(i.EANOffer), refTo(i.MPNOffer), refTo(i.ProjectID), i.Buyer, i.ID)
}

// CopyItem adds an item with everything that is known about the item id: its offers,
// choices, answers, searches and prices. The fields of the new item itself are i's.
func (t *Tx) CopyItem(id int64, i Item) (int64, error) {
	learned := []*int64{&i.BrandOffer, &i.EANOffer, &i.MPNOffer}
	var err error
	if i.ID, err = t.InsertItem(i); err != nil {
		return 0, err
	}
	offers, err := t.OffersOf(id)
	if err != nil {
		return 0, err
	}
	copies := map[int64]int64{} // the ID of each offer's copy
	for _, o := range offers {
		from := o.ID
		o.ItemID = i.ID
		if copies[from], err = t.InsertOffer(o); err != nil {
			return 0, err
		}
		err := t.exec(`INSERT INTO price_points (item_id, offer_id, shop_id, at, price, currency, vat_included, dkk)
			SELECT ?, ?, shop_id, at, price, currency, vat_included, dkk FROM price_points WHERE offer_id = ? ORDER BY id`, i.ID, copies[from], from)
		if err != nil {
			return 0, err
		}
	}
	for _, offer := range learned {
		*offer = copies[*offer]
	}
	variants, err := t.Variants(id)
	if err != nil {
		return 0, err
	}
	for n := range variants {
		variants[n].OfferID = copies[variants[n].OfferID]
	}
	return i.ID, errors.Join(
		t.UpdateItem(i),
		t.SetVariants(i.ID, variants),
		t.exec(`INSERT INTO answers (item_id, shop_id, url, variant, accepted) SELECT ?, shop_id, url, variant, accepted FROM answers WHERE item_id = ?`, i.ID, id),
		t.exec(`INSERT INTO searches (item_id, shop_id, state, seq, error, error_code, tries, retry_at)
			SELECT ?, shop_id, state, seq, error, error_code, tries, retry_at FROM searches WHERE item_id = ?`, i.ID, id),
	)
}

// DeleteItem removes an item on the list and everything that belongs to it.
func (t *Tx) DeleteItem(id int64) error {
	return t.change(`DELETE FROM items WHERE status = 'active' AND id = ?`, id)
}

// Variant is one choice for an item, such as a colour.
type Variant struct {
	ID, Name, URL  string
	OfferID        int64     // the offer whose page lists it
	ReadAt         time.Time // when it did
	ImageID        int64
	Price          *shop.Money
	VATIncluded    bool
	VATConverted   bool
	Listed         *shop.Money
	QuantityPrices []shop.QuantityPrice
	Stock          shop.Stock
	EAN, MPN       string
}

const variantColumns = `variant_id, offer_id, read_at, name, url, image_id, price, currency, vat_included, vat_converted, listed, listed_currency,
	quantity_prices, stock, ean, mpn`

func scanVariant(scan func(...any) error) (Variant, error) {
	var v Variant
	var price, listed *int64
	var currency, listedCurrency string
	err := scan(&v.ID, &v.OfferID, ms{&v.ReadAt}, &v.Name, &v.URL, ref{&v.ImageID}, &price, &currency, &v.VATIncluded, &v.VATConverted,
		&listed, &listedCurrency, prices{&v.QuantityPrices}, &v.Stock, &v.EAN, &v.MPN)
	v.Price, v.Listed = money(price, currency), money(listed, listedCurrency)
	return v, err
}

// Variants returns the choices for an item, in the shop's order.
func (t *Tx) Variants(itemID int64) ([]Variant, error) {
	return list(t, scanVariant, `SELECT `+variantColumns+` FROM variants WHERE item_id = ? ORDER BY pos`, itemID)
}

// SetVariants replaces the choices for an item.
func (t *Tx) SetVariants(itemID int64, vs []Variant) error {
	if err := t.exec(`DELETE FROM variants WHERE item_id = ?`, itemID); err != nil {
		return err
	}
	for pos, v := range vs {
		price, currency := amount(v.Price)
		listed, listedCurrency := amount(v.Listed)
		// A shop that lists the same choice twice gets it once.
		err := t.exec(`INSERT INTO variants (item_id, pos, `+variantColumns+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			itemID, pos, v.ID, v.OfferID, at(v.ReadAt), v.Name, v.URL, refTo(v.ImageID), price, currency, v.VATIncluded, v.VATConverted,
			listed, listedCurrency, pricesTo(v.QuantityPrices), v.Stock, v.EAN, v.MPN)
		if err != nil {
			return err
		}
	}
	return nil
}

func money(minor *int64, currency string) *shop.Money {
	if minor == nil {
		return nil
	}
	return &shop.Money{Minor: *minor, Currency: currency}
}

func amount(m *shop.Money) (*int64, string) {
	if m == nil {
		return nil, ""
	}
	return &m.Minor, m.Currency
}
