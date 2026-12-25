package store

import "time"

// Search states.
const (
	Searching = "searching"
	Found     = "found"
	None      = "none"
	Failed    = "error"
)

// Search is the search for an item at one other shop.
type Search struct {
	ItemID           int64
	ShopID, ShopName string
	State            string
	Seq              int64
	Error, ErrorCode string
	Tries            int       // how often it was tried again by itself
	RetryAt          time.Time // when to do that next, if it failed
}

const searchQuery = `SELECT q.item_id, q.shop_id, s.name, q.state, q.seq, q.error, q.error_code, q.tries, q.retry_at
	FROM searches q JOIN shops s ON s.id = q.shop_id JOIN items i ON i.id = q.item_id WHERE i.status = 'active' `

func scanSearch(scan func(...any) error) (Search, error) {
	var s Search
	err := scan(&s.ItemID, &s.ShopID, &s.ShopName, &s.State, &s.Seq, &s.Error, &s.ErrorCode, &s.Tries, ms{&s.RetryAt})
	return s, err
}

// ActiveSearches returns the searches of all items on the list.
func (t *Tx) ActiveSearches() ([]Search, error) {
	return list(t, scanSearch, searchQuery+`ORDER BY q.item_id, s.name`)
}

// SearchesOf returns the searches of one item on the list.
func (t *Tx) SearchesOf(itemID int64) ([]Search, error) {
	return list(t, scanSearch, searchQuery+`AND q.item_id = ? ORDER BY s.name`, itemID)
}

// ActiveSearch returns one search of an item on the list.
func (t *Tx) ActiveSearch(itemID int64, shopID string) (Search, error) {
	return one(t, scanSearch, searchQuery+`AND q.item_id = ? AND q.shop_id = ?`, itemID, shopID)
}

// QueueSearch marks that an item must be looked for at a shop, also if that is being
// done right now with older details.
func (t *Tx) QueueSearch(itemID int64, shopID string) error {
	return t.exec(`INSERT INTO searches (item_id, shop_id, state, seq, error, error_code, tries) VALUES (?, ?, 'searching', 1, '', '', 0)
		ON CONFLICT DO UPDATE SET state = 'searching', seq = seq + 1, error = '', error_code = '', tries = 0, retry_at = NULL`, itemID, shopID)
}

// RetrySearches queues the failed searches whose time has come.
func (t *Tx) RetrySearches(now time.Time) error {
	return t.exec(`UPDATE searches SET state = 'searching', seq = seq + 1, error = '', error_code = '', tries = tries + 1, retry_at = NULL
		WHERE state = 'error' AND retry_at <= ? AND item_id IN (SELECT id FROM items WHERE status = 'active')`, at(now))
}

// FinishSearch writes the outcome of s. If the search was asked for again since s was
// read, nothing changes and done is false.
func (t *Tx) FinishSearch(s Search) (done bool, err error) {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE searches SET state = ?, error = ?, error_code = ?, retry_at = ? WHERE item_id = ? AND shop_id = ? AND seq = ?`,
		s.State, s.Error, s.ErrorCode, at(s.RetryAt), s.ItemID, s.ShopID, s.Seq)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteSearch removes the search for an item at a shop.
func (t *Tx) DeleteSearch(itemID int64, shopID string) error {
	return t.exec(`DELETE FROM searches WHERE item_id = ? AND shop_id = ?`, itemID, shopID)
}
