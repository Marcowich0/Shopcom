package store

import (
	"errors"
	"time"
)

// Purchase is one order that was placed at a shop.
type Purchase struct {
	ID               int64
	ShopID, ShopName string
	At               time.Time
	Shipping         int64
	Lines            []PurchaseLine
}

// PurchaseLine is a copy of an item and its price when it was bought.
type PurchaseLine struct {
	PurchaseID      int64
	ItemID, OfferID int64
	Name, Variant   string
	ImageID         int64
	URL             string
	Quantity        int64
	UnitPrice       int64
}

func scanPurchase(scan func(...any) error) (Purchase, error) {
	var p Purchase
	err := scan(&p.ID, &p.ShopID, &p.ShopName, ms{&p.At}, &p.Shipping)
	return p, err
}

func scanPurchaseLine(scan func(...any) error) (PurchaseLine, error) {
	var l PurchaseLine
	err := scan(&l.PurchaseID, &l.ItemID, &l.OfferID, &l.Name, &l.Variant, ref{&l.ImageID}, &l.URL, &l.Quantity, &l.UnitPrice)
	return l, err
}

const lineColumns = `purchase_id, item_id, offer_id, name, variant, image_id, url, quantity, unit_price`

// AddPurchase records p and takes its items off the list. It returns ErrNotFound if
// one of them is not on the list.
func (t *Tx) AddPurchase(p Purchase) (int64, error) {
	id, err := t.insert(`INSERT INTO purchases (shop_id, shop_name, at, shipping) VALUES (?, ?, ?, ?)`, p.ShopID, p.ShopName, at(p.At), p.Shipping)
	if err != nil {
		return 0, err
	}
	for pos, l := range p.Lines {
		if err := t.change(`UPDATE items SET status = 'purchased' WHERE id = ? AND status = 'active'`, l.ItemID); err != nil {
			return 0, err
		}
		err := t.exec(`INSERT INTO purchase_lines (pos, `+lineColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			pos, id, l.ItemID, l.OfferID, l.Name, l.Variant, refTo(l.ImageID), l.URL, l.Quantity, l.UnitPrice)
		if err != nil {
			return 0, err
		}
	}
	return id, nil
}

// Purchases returns every purchase, newest first.
func (t *Tx) Purchases() ([]Purchase, error) {
	ps, err := list(t, scanPurchase, `SELECT id, shop_id, shop_name, at, shipping FROM purchases ORDER BY at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	lines, err := list(t, scanPurchaseLine, `SELECT `+lineColumns+` FROM purchase_lines ORDER BY purchase_id, pos`)
	if err != nil {
		return nil, err
	}
	index := make(map[int64]int, len(ps))
	for i, p := range ps {
		index[p.ID] = i
	}
	for _, l := range lines {
		p := &ps[index[l.PurchaseID]]
		p.Lines = append(p.Lines, l)
	}
	return ps, nil
}

// PurchaseWith returns the purchase that an item is in.
func (t *Tx) PurchaseWith(itemID int64) (Purchase, error) {
	p, err := one(t, scanPurchase, `SELECT id, shop_id, shop_name, at, shipping FROM purchases
		WHERE id = (SELECT purchase_id FROM purchase_lines WHERE item_id = ?)`, itemID)
	if err != nil {
		return p, err
	}
	p.Lines, err = list(t, scanPurchaseLine, `SELECT `+lineColumns+` FROM purchase_lines WHERE purchase_id = ? ORDER BY pos`, p.ID)
	return p, err
}

// UndoPurchase removes a purchase and puts its items back on the list as they were.
// It returns their IDs.
func (t *Tx) UndoPurchase(id int64) ([]int64, error) {
	items, err := list(t, scanInt, `SELECT item_id FROM purchase_lines WHERE purchase_id = ? ORDER BY pos`, id)
	if err != nil {
		return nil, err
	}
	err = errors.Join(
		t.exec(`UPDATE items SET status = 'active' WHERE id IN (SELECT item_id FROM purchase_lines WHERE purchase_id = ?)`, id),
		t.change(`DELETE FROM purchases WHERE id = ?`, id),
	)
	return items, err
}
