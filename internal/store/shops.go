package store

import "time"

// Shop is a shop and Marc's shipping rule for it.
type Shop struct {
	ID, Name  string
	Fee       *int64 // øre; nil if Marc has set no rule
	FreeFrom  *int64
	LastError string
	RetryAt   time.Time
}

func scanShop(scan func(...any) error) (Shop, error) {
	var s Shop
	err := scan(&s.ID, &s.Name, &s.Fee, &s.FreeFrom, &s.LastError, ms{&s.RetryAt})
	return s, err
}

const shopColumns = `id, name, fee, free_from, last_error, retry_at`

// Shops returns every shop, by name.
func (t *Tx) Shops() ([]Shop, error) {
	return list(t, scanShop, `SELECT `+shopColumns+` FROM shops ORDER BY name COLLATE NOCASE, id`)
}

// Shop returns one shop.
func (t *Tx) Shop(id string) (Shop, error) {
	return one(t, scanShop, `SELECT `+shopColumns+` FROM shops WHERE id = ?`, id)
}

// AddShop makes sure a shop exists. It does not rename one that does.
func (t *Tx) AddShop(id, name string) error {
	return t.exec(`INSERT INTO shops (id, name) VALUES (?, ?) ON CONFLICT DO NOTHING`, id, name)
}

// NameShop adds a shop or gives it a new name.
func (t *Tx) NameShop(id, name string) error {
	return t.exec(`INSERT INTO shops (id, name) VALUES (?, ?) ON CONFLICT DO UPDATE SET name = excluded.name`, id, name)
}

// SetShippingRule sets Marc's rule for a shop, or removes it if fee is nil.
func (t *Tx) SetShippingRule(id string, fee, freeFrom *int64) error {
	return t.change(`UPDATE shops SET fee = ?, free_from = ? WHERE id = ?`, fee, freeFrom, id)
}

// SetShopError records the last problem with a shop, or "" when it works.
func (t *Tx) SetShopError(id, message string, retryAt time.Time) error {
	return t.exec(`UPDATE shops SET last_error = ?, retry_at = ? WHERE id = ? AND (last_error <> ? OR retry_at IS NOT ?)`,
		message, at(retryAt), id, message, at(retryAt))
}
