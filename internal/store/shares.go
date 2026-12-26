package store

import "time"

// Share is an order that anyone who knows Token can see until ExpiresAt.
type Share struct {
	ID               int64
	Token            string
	ShopName         string
	Shipping         int64
	ShippingEstimate bool
	CreatedAt        time.Time
	ExpiresAt        time.Time
	Lines            []ShareLine
}

// ShareLine is a copy of one line of the order.
type ShareLine struct {
	ShareID       int64
	Name, Variant string
	ImageID       int64
	URL           string
	Quantity      int64
	UnitPrice     int64
	Estimate      bool
}

func scanShare(scan func(...any) error) (Share, error) {
	var s Share
	err := scan(&s.ID, &s.Token, &s.ShopName, &s.Shipping, &s.ShippingEstimate, ms{&s.CreatedAt}, ms{&s.ExpiresAt})
	return s, err
}

func scanShareLine(scan func(...any) error) (ShareLine, error) {
	var l ShareLine
	err := scan(&l.ShareID, &l.Name, &l.Variant, ref{&l.ImageID}, &l.URL, &l.Quantity, &l.UnitPrice, &l.Estimate)
	return l, err
}

const (
	shareQuery       = `SELECT id, token, shop_name, shipping, shipping_estimate, created_at, expires_at FROM shares `
	shareLineColumns = `share_id, name, variant, image_id, url, quantity, unit_price, estimate`
	shareLineQuery   = `SELECT ` + shareLineColumns + ` FROM share_lines `
)

// AddShare stores s and returns its ID.
func (t *Tx) AddShare(s Share) (int64, error) {
	id, err := t.insert(`INSERT INTO shares (token, shop_name, shipping, shipping_estimate, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		s.Token, s.ShopName, s.Shipping, s.ShippingEstimate, at(s.CreatedAt), at(s.ExpiresAt))
	if err != nil {
		return 0, err
	}
	for pos, l := range s.Lines {
		err := t.exec(`INSERT INTO share_lines (pos, `+shareLineColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			pos, id, l.Name, l.Variant, refTo(l.ImageID), l.URL, l.Quantity, l.UnitPrice, l.Estimate)
		if err != nil {
			return 0, err
		}
	}
	return id, nil
}

// Shares returns every share that has not expired, newest first.
func (t *Tx) Shares(now time.Time) ([]Share, error) {
	shares, err := list(t, scanShare, shareQuery+`WHERE expires_at > ? ORDER BY created_at DESC, id DESC`, at(now))
	for i := range shares {
		if err != nil {
			break
		}
		shares[i].Lines, err = t.shareLines(shares[i].ID)
	}
	return shares, err
}

// ShareWith returns the share with a token, unless it has expired.
func (t *Tx) ShareWith(token string, now time.Time) (Share, error) {
	s, err := one(t, scanShare, shareQuery+`WHERE token = ? AND expires_at > ?`, token, at(now))
	if err != nil {
		return s, err
	}
	s.Lines, err = t.shareLines(s.ID)
	return s, err
}

func (t *Tx) shareLines(id int64) ([]ShareLine, error) {
	return list(t, scanShareLine, shareLineQuery+`WHERE share_id = ? ORDER BY pos`, id)
}

// RenewShare lets a share start again, with the same token.
func (t *Tx) RenewShare(id int64, created, expires time.Time) error {
	return t.change(`UPDATE shares SET created_at = ?, expires_at = ? WHERE id = ?`, at(created), at(expires), id)
}

// DeleteShare ends a share.
func (t *Tx) DeleteShare(id int64) error { return t.change(`DELETE FROM shares WHERE id = ?`, id) }

// DeleteOldShares removes the shares that have expired.
func (t *Tx) DeleteOldShares(now time.Time) error {
	return t.exec(`DELETE FROM shares WHERE expires_at <= ?`, at(now))
}
