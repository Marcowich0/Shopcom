package store

import (
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// Item statuses.
const (
	Active    = "active"
	Purchased = "purchased"
)

// Item is something on the list, or bought.
type Item struct {
	ID                    int64
	Status                string
	Name, Brand, EAN, MPN string
	Notes                 string
	ImageID               int64 // 0 is none
	Priority              string
	Quantity              int64
	Group                 shop.Group
	NeedsChoice           bool  // Marc has to pick a variant first
	EANOffer, MPNOffer    int64 // the offer the code was learned from, or 0
	CreatedAt             time.Time
}

const itemColumns = `id, status, name, brand, ean, mpn, notes, image_id, priority, quantity, grp, needs_choice, ean_offer, mpn_offer, created_at`

func scanItem(scan func(...any) error) (Item, error) {
	var i Item
	err := scan(&i.ID, &i.Status, &i.Name, &i.Brand, &i.EAN, &i.MPN, &i.Notes, ref{&i.ImageID}, &i.Priority, &i.Quantity,
		&i.Group, &i.NeedsChoice, ref{&i.EANOffer}, ref{&i.MPNOffer}, ms{&i.CreatedAt})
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
	return t.insert(`INSERT INTO items (status, name, brand, ean, mpn, notes, image_id, priority, quantity, grp, needs_choice, ean_offer, mpn_offer, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		i.Status, i.Name, i.Brand, i.EAN, i.MPN, i.Notes, refTo(i.ImageID), i.Priority, i.Quantity, i.Group, i.NeedsChoice,
		refTo(i.EANOffer), refTo(i.MPNOffer), at(i.CreatedAt))
}

// UpdateItem writes every field of i.
func (t *Tx) UpdateItem(i Item) error {
	return t.change(`UPDATE items SET status = ?, name = ?, brand = ?, ean = ?, mpn = ?, notes = ?, image_id = ?, priority = ?,
		quantity = ?, grp = ?, needs_choice = ?, ean_offer = ?, mpn_offer = ? WHERE id = ?`,
		i.Status, i.Name, i.Brand, i.EAN, i.MPN, i.Notes, refTo(i.ImageID), i.Priority, i.Quantity, i.Group, i.NeedsChoice,
		refTo(i.EANOffer), refTo(i.MPNOffer), i.ID)
}

// DeleteItem removes an item on the list and everything that belongs to it.
func (t *Tx) DeleteItem(id int64) error {
	return t.change(`DELETE FROM items WHERE status = 'active' AND id = ?`, id)
}

// Variant is one choice for an item, such as a colour.
type Variant struct {
	ID, Name, URL string
	ImageID       int64
	Price         *shop.Money
	VATIncluded   bool
	Stock         shop.Stock
	EAN, MPN      string
}

func scanVariant(scan func(...any) error) (Variant, error) {
	var v Variant
	var price *int64
	var currency string
	err := scan(&v.ID, &v.Name, &v.URL, ref{&v.ImageID}, &price, &currency, &v.VATIncluded, &v.Stock, &v.EAN, &v.MPN)
	v.Price = money(price, currency)
	return v, err
}

// Variants returns the choices for an item, in the shop's order.
func (t *Tx) Variants(itemID int64) ([]Variant, error) {
	return list(t, scanVariant, `SELECT variant_id, name, url, image_id, price, currency, vat_included, stock, ean, mpn
		FROM variants WHERE item_id = ? ORDER BY pos`, itemID)
}

// SetVariants replaces the choices for an item.
func (t *Tx) SetVariants(itemID int64, vs []Variant) error {
	if err := t.exec(`DELETE FROM variants WHERE item_id = ?`, itemID); err != nil {
		return err
	}
	for pos, v := range vs {
		price, currency := amount(v.Price)
		// A shop that lists the same choice twice gets it once.
		err := t.exec(`INSERT INTO variants (item_id, variant_id, pos, name, url, image_id, price, currency, vat_included, stock, ean, mpn)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			itemID, v.ID, pos, v.Name, v.URL, refTo(v.ImageID), price, currency, v.VATIncluded, v.Stock, v.EAN, v.MPN)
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
