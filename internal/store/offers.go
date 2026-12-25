package store

import (
	"errors"
	"time"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// Offer states.
const (
	Accepted  = "accepted"
	Suggested = "suggested"
	Rejected  = "rejected"
)

// Where an offer came from.
const (
	FromLink   = "link"
	FromSearch = "search"
	FromHand   = "manual"
)

// Offer is an item at one shop.
type Offer struct {
	ID, ItemID         int64
	ShopID             string
	ShopName           string // read only, from the shop
	URL                string // "" if there is none
	Link               string // as Marc pasted it
	Name, Brand        string
	EAN, MPN           string
	ImageID            int64
	Variant, VariantID string
	State, Source      string
	MatchReason        string
	Price              *shop.Money // the last one the shop showed
	VATIncluded        bool        // whether VAT is in Price, QuantityPrices and Shipping
	VATConverted       bool        // whether Danish VAT replaced another country's
	Listed             *shop.Money // what the shop showed, if Price was made from it
	QuantityPrices     []shop.QuantityPrice
	PriceAt            time.Time // when Price was last seen
	PriceDeclined      bool      // Marc prefers his own price to this one
	ManualPrice        *int64    // DKK with VAT
	ManualAt           time.Time
	Stock              shop.Stock
	ManualStock        bool
	Delivery           string
	Shipping           *shop.Money
	ShippingUncertain  bool // home delivery may cost more than Shipping
	NoShippingRule     bool // the shop's own shipping rule leaves it out
	ManualShipping     *int64
	CheckedAt          time.Time
	Error, ErrorCode   string // of the last check
	CreatedAt          time.Time
}

const offerColumns = `o.id, o.item_id, o.shop_id, s.name, o.url, o.link, o.name, o.brand, o.ean, o.mpn, o.image_id, o.variant, o.variant_id,
	o.state, o.source, o.match_reason, o.price, o.currency, o.vat_included, o.vat_converted, o.listed, o.listed_currency,
	o.quantity_prices, o.price_at, o.price_declined, o.manual_price, o.manual_at,
	o.stock, o.manual_stock, o.delivery, o.shipping, o.ship_currency, o.ship_uncertain, o.no_ship_rule, o.manual_shipping, o.checked_at, o.error, o.error_code, o.created_at`

const offerTables = ` FROM offers o JOIN shops s ON s.id = o.shop_id JOIN items i ON i.id = o.item_id `

func scanOffer(scan func(...any) error) (Offer, error) {
	var o Offer
	var price, listed, shipping *int64
	var currency, listedCurrency, shipCurrency string
	err := scan(&o.ID, &o.ItemID, &o.ShopID, &o.ShopName, &o.URL, &o.Link, &o.Name, &o.Brand, &o.EAN, &o.MPN, ref{&o.ImageID},
		&o.Variant, &o.VariantID, &o.State, &o.Source, &o.MatchReason, &price, &currency, &o.VATIncluded, &o.VATConverted,
		&listed, &listedCurrency, prices{&o.QuantityPrices}, ms{&o.PriceAt},
		&o.PriceDeclined, &o.ManualPrice, ms{&o.ManualAt}, &o.Stock, &o.ManualStock, &o.Delivery, &shipping, &shipCurrency,
		&o.ShippingUncertain, &o.NoShippingRule, &o.ManualShipping, ms{&o.CheckedAt}, &o.Error, &o.ErrorCode, ms{&o.CreatedAt})
	o.Price, o.Listed, o.Shipping = money(price, currency), money(listed, listedCurrency), money(shipping, shipCurrency)
	return o, err
}

// ActiveOffers returns the offers of every item on the list, oldest first.
func (t *Tx) ActiveOffers() ([]Offer, error) {
	return list(t, scanOffer, `SELECT `+offerColumns+offerTables+`WHERE i.status = 'active' ORDER BY o.id`)
}

// OffersOf returns the offers of one item, oldest first.
func (t *Tx) OffersOf(itemID int64) ([]Offer, error) {
	return list(t, scanOffer, `SELECT `+offerColumns+offerTables+`WHERE o.item_id = ? ORDER BY o.id`, itemID)
}

// ActiveOffer returns an offer of an item on the list.
func (t *Tx) ActiveOffer(id int64) (Offer, error) {
	return one(t, scanOffer, `SELECT `+offerColumns+offerTables+`WHERE i.status = 'active' AND o.id = ?`, id)
}

func (o Offer) values() []any {
	price, currency := amount(o.Price)
	listed, listedCurrency := amount(o.Listed)
	shipping, shipCurrency := amount(o.Shipping)
	return []any{o.ShopID, o.URL, o.Link, o.Name, o.Brand, o.EAN, o.MPN, refTo(o.ImageID), o.Variant, o.VariantID, o.State, o.Source,
		o.MatchReason, price, currency, o.VATIncluded, o.VATConverted, listed, listedCurrency, pricesTo(o.QuantityPrices), at(o.PriceAt),
		o.PriceDeclined, o.ManualPrice, at(o.ManualAt), o.Stock, o.ManualStock,
		o.Delivery, shipping, shipCurrency, o.ShippingUncertain, o.NoShippingRule, o.ManualShipping, at(o.CheckedAt), o.Error, o.ErrorCode}
}

// InsertOffer adds o and returns its ID.
func (t *Tx) InsertOffer(o Offer) (int64, error) {
	return t.insert(`INSERT INTO offers (shop_id, url, link, name, brand, ean, mpn, image_id, variant, variant_id, state, source,
		match_reason, price, currency, vat_included, vat_converted, listed, listed_currency, quantity_prices, price_at, price_declined,
		manual_price, manual_at, stock, manual_stock, delivery, shipping, ship_currency, ship_uncertain, no_ship_rule, manual_shipping, checked_at, error, error_code, item_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		append(o.values(), o.ItemID, at(o.CreatedAt))...)
}

// UpdateOffer writes every field of o except its item, name of the shop and creation.
func (t *Tx) UpdateOffer(o Offer) error {
	return t.change(`UPDATE offers SET shop_id = ?, url = ?, link = ?, name = ?, brand = ?, ean = ?, mpn = ?, image_id = ?, variant = ?,
		variant_id = ?, state = ?, source = ?, match_reason = ?, price = ?, currency = ?, vat_included = ?, vat_converted = ?,
		listed = ?, listed_currency = ?, quantity_prices = ?, price_at = ?,
		price_declined = ?, manual_price = ?, manual_at = ?, stock = ?, manual_stock = ?, delivery = ?, shipping = ?,
		ship_currency = ?, ship_uncertain = ?, no_ship_rule = ?, manual_shipping = ?, checked_at = ?, error = ?, error_code = ? WHERE id = ?`,
		append(o.values(), o.ID)...)
}

// DeleteOffer removes an offer. Its prices stay in the history of the item.
func (t *Tx) DeleteOffer(id int64) error { return t.change(`DELETE FROM offers WHERE id = ?`, id) }

// SetAnswer remembers whether Marc says o is the same product as its item.
func (t *Tx) SetAnswer(o Offer, accepted bool) error {
	return t.exec(`INSERT INTO answers (item_id, shop_id, url, variant, accepted) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET accepted = excluded.accepted`, o.ItemID, o.ShopID, o.URL, o.Variant, accepted)
}

// ForgetAnswer makes o an open question again.
func (t *Tx) ForgetAnswer(o Offer) error {
	return t.exec(`DELETE FROM answers WHERE item_id = ? AND shop_id = ? AND url = ? AND variant = ?`, o.ItemID, o.ShopID, o.URL, o.Variant)
}

// ForgetAnswers makes every offer of an item an open question again.
func (t *Tx) ForgetAnswers(itemID int64) error {
	return t.exec(`DELETE FROM answers WHERE item_id = ?`, itemID)
}

// Answer returns Marc's answer about o, and whether there is one.
func (t *Tx) Answer(o Offer) (accepted, known bool, err error) {
	n, err := one(t, scanInt, `SELECT accepted FROM answers WHERE item_id = ? AND shop_id = ? AND url = ? AND variant = ?`,
		o.ItemID, o.ShopID, o.URL, o.Variant)
	if errors.Is(err, ErrNotFound) {
		return false, false, nil
	}
	return n == 1, err == nil, err
}

// PricePoint is a price that an offer changed to.
type PricePoint struct {
	ItemID, OfferID int64
	ShopID          string
	At              time.Time
	Price           shop.Money // as listed
	VATIncluded     bool
	DKK             int64 // øre with VAT, that day
}

func scanPoint(scan func(...any) error) (PricePoint, error) {
	var p PricePoint
	err := scan(&p.ItemID, &p.OfferID, &p.ShopID, ms{&p.At}, &p.Price.Minor, &p.Price.Currency, &p.VATIncluded, &p.DKK)
	return p, err
}

// AddPricePoint adds p, unless the offer already had that price.
func (t *Tx) AddPricePoint(p PricePoint) error {
	last, err := one(t, scanPoint, `SELECT item_id, offer_id, shop_id, at, price, currency, vat_included, dkk
		FROM price_points WHERE offer_id = ? ORDER BY id DESC LIMIT 1`, p.OfferID)
	if err == nil && last.Price == p.Price && last.VATIncluded == p.VATIncluded {
		return nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return t.exec(`INSERT INTO price_points (item_id, offer_id, shop_id, at, price, currency, vat_included, dkk) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ItemID, p.OfferID, p.ShopID, at(p.At), p.Price.Minor, p.Price.Currency, p.VATIncluded, p.DKK)
}

// PricePoints returns the price history of an item, oldest first.
func (t *Tx) PricePoints(itemID int64) ([]PricePoint, error) {
	return list(t, scanPoint, `SELECT item_id, offer_id, shop_id, at, price, currency, vat_included, dkk
		FROM price_points WHERE item_id = ? ORDER BY at, id`, itemID)
}
