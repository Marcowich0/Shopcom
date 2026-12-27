package store

import (
	"encoding/json"
	"time"

	"github.com/Marcowich0/Shopcom/internal/parcel"
)

// States of a Mail.
const (
	MailWaiting = "waiting"
	MailRead    = "read"
	MailFailed  = "failed"
)

// Mail is a mail that was forwarded to Shopcom.
type Mail struct {
	ID                 int64
	Key                string // the same each time the same mail arrives
	From, Subject      string
	SentAt, ReceivedAt time.Time
	Text               string
	Links              []string
	Cut                bool // the end of Text is missing
	State              string
	Summary, Error     string
	Tries              int
	RetryAt            time.Time
}

func scanMail(scan func(...any) error) (Mail, error) {
	var m Mail
	var links string
	err := scan(&m.ID, &m.Key, &m.From, &m.Subject, ms{&m.SentAt}, ms{&m.ReceivedAt}, &m.Text, &links, &m.Cut, &m.State, &m.Summary, &m.Error, &m.Tries, ms{&m.RetryAt})
	if err == nil {
		err = json.Unmarshal([]byte(links), &m.Links)
	}
	return m, err
}

const mailQuery = `SELECT id, message_key, sender, subject, sent_at, received_at, text, links, cut, state, summary, error, tries, retry_at FROM mails `

// AddMail stores a new mail. known is true, and nothing changes, if it is there already.
func (t *Tx) AddMail(m Mail) (known bool, err error) {
	links, err := json.Marshal(append([]string{}, m.Links...))
	if err != nil {
		return false, err
	}
	res, err := t.tx.ExecContext(t.ctx, `INSERT INTO mails (message_key, sender, subject, sent_at, received_at, text, links, cut, state, summary, error, tries, retry_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (message_key) DO NOTHING`,
		m.Key, m.From, m.Subject, at(m.SentAt), at(m.ReceivedAt), m.Text, string(links), m.Cut, m.State, m.Summary, m.Error, m.Tries, at(m.RetryAt))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 0, err
}

// Mail returns one mail.
func (t *Tx) Mail(id int64) (Mail, error) { return one(t, scanMail, mailQuery+`WHERE id = ?`, id) }

// Mails returns every mail, newest first.
func (t *Tx) Mails() ([]Mail, error) {
	return list(t, scanMail, mailQuery+`ORDER BY received_at DESC, id DESC`)
}

// MailsSince counts the mails that arrived after a moment.
func (t *Tx) MailsSince(after time.Time) (int64, error) {
	return one(t, scanInt, `SELECT count(*) FROM mails WHERE received_at > ?`, at(after))
}

// NextMail returns the first mail that is to be read now.
func (t *Tx) NextMail(now time.Time) (Mail, error) {
	return one(t, scanMail, mailQuery+`WHERE state = 'waiting' AND (retry_at IS NULL OR retry_at <= ?) ORDER BY id LIMIT 1`, at(now))
}

// SetMail saves how reading a mail went.
func (t *Tx) SetMail(m Mail) error {
	return t.change(`UPDATE mails SET state = ?, summary = ?, error = ?, tries = ?, retry_at = ? WHERE id = ?`, m.State, m.Summary, m.Error, m.Tries, at(m.RetryAt), m.ID)
}

// RequeueMails has every mail read now that was not.
func (t *Tx) RequeueMails() error {
	return t.exec(`UPDATE mails SET state = 'waiting', error = '', tries = 0, retry_at = NULL WHERE state <> 'read'`)
}

// DeleteOldMails removes the mails that arrived before a moment.
func (t *Tx) DeleteOldMails(before time.Time) error {
	return t.exec(`DELETE FROM mails WHERE received_at < ?`, at(before))
}

// Parcel is something on its way. Days are written as 2006-01-02.
type Parcel struct {
	ID                      int64
	PurchaseID              int64
	Shop, Contents          string
	OrderNumber             string
	Carrier                 string
	TrackingNumber          string
	TrackingURL             string
	Status                  parcel.Status
	StatusAt                time.Time // when that was last said
	ExpectedFrom            string
	ExpectedTo              string
	PickupPlace, PickupCode string
	PickupBy                string
	CreatedAt               time.Time
}

func scanParcel(scan func(...any) error) (Parcel, error) {
	var p Parcel
	err := scan(&p.ID, ref{&p.PurchaseID}, &p.Shop, &p.Contents, &p.OrderNumber, &p.Carrier, &p.TrackingNumber, &p.TrackingURL, &p.Status, ms{&p.StatusAt},
		&p.ExpectedFrom, &p.ExpectedTo, &p.PickupPlace, &p.PickupCode, &p.PickupBy, ms{&p.CreatedAt})
	return p, err
}

const parcelColumns = `purchase_id, shop, contents, order_number, carrier, tracking_number, tracking_url, status, status_at,
	expected_from, expected_to, pickup_place, pickup_code, pickup_by, created_at`

func (p Parcel) values() []any {
	return []any{refTo(p.PurchaseID), p.Shop, p.Contents, p.OrderNumber, p.Carrier, p.TrackingNumber, p.TrackingURL, string(p.Status), at(p.StatusAt),
		p.ExpectedFrom, p.ExpectedTo, p.PickupPlace, p.PickupCode, p.PickupBy, at(p.CreatedAt)}
}

// Parcels returns every parcel, the one last heard of first.
func (t *Tx) Parcels() ([]Parcel, error) {
	return list(t, scanParcel, `SELECT id, `+parcelColumns+` FROM parcels ORDER BY status_at DESC, id DESC`)
}

// Parcel returns one parcel.
func (t *Tx) Parcel(id int64) (Parcel, error) {
	return one(t, scanParcel, `SELECT id, `+parcelColumns+` FROM parcels WHERE id = ?`, id)
}

// AddParcel stores a new parcel.
func (t *Tx) AddParcel(p Parcel) (int64, error) {
	return t.insert(`INSERT INTO parcels (`+parcelColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.values()...)
}

// SetParcel replaces a parcel.
func (t *Tx) SetParcel(p Parcel) error {
	return t.change(`UPDATE parcels SET (`+parcelColumns+`) = (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) WHERE id = ?`, append(p.values(), p.ID)...)
}

// DeleteParcel removes a parcel and its events.
func (t *Tx) DeleteParcel(id int64) error { return t.change(`DELETE FROM parcels WHERE id = ?`, id) }

// ParcelEvent is something that happened to a parcel.
type ParcelEvent struct {
	ParcelID    int64
	MailID      int64 // the mail that said so, or 0 if it is gone or Marc said it
	At          time.Time
	Status      parcel.Status
	Text, Place string
}

func scanParcelEvent(scan func(...any) error) (ParcelEvent, error) {
	var e ParcelEvent
	err := scan(&e.ParcelID, ref{&e.MailID}, ms{&e.At}, &e.Status, &e.Text, &e.Place)
	return e, err
}

// ParcelEvents returns what happened to every parcel, newest first.
func (t *Tx) ParcelEvents() ([]ParcelEvent, error) {
	return list(t, scanParcelEvent, `SELECT parcel_id, mail_id, at, status, text, place FROM parcel_events ORDER BY at DESC, id DESC`)
}

// AddParcelEvent stores something that happened.
func (t *Tx) AddParcelEvent(e ParcelEvent) error {
	return t.exec(`INSERT INTO parcel_events (parcel_id, mail_id, at, status, text, place) VALUES (?, ?, ?, ?, ?, ?)`,
		e.ParcelID, refTo(e.MailID), at(e.At), string(e.Status), e.Text, e.Place)
}
