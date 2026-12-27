package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Marcowich0/Shopcom/internal/mail"
	"github.com/Marcowich0/Shopcom/internal/parcel"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	// AnthropicKey names the API key that mails are read with.
	AnthropicKey = "anthropic"

	mailLane = "mail"
	// keepMails is how long a mail can be looked at. The parcels stay.
	keepMails = 14 * 24 * time.Hour
	// maxMails is how many mails count in mailsPer. Each costs a little, so somebody who
	// finds the address cannot make it cost much.
	maxMails = 200
	mailsPer = 24 * time.Hour
	// readMailTimeout covers the attempts that the reader makes by itself.
	readMailTimeout = 4 * time.Minute
	// A mail that got no answer is tried this many times, the second time after
	// retryMailAfter and each next one after twice as long.
	maxMailTries   = 6
	retryMailAfter = 10 * time.Minute

	// What is told about when a mail is read.
	toldParcels      = 40
	toldPurchases    = 30
	toldItems        = 15
	deliveredCounts  = 14 * 24 * time.Hour
	purchaseCounts   = 60 * 24 * time.Hour
	maxParcelUpdates = 20

	shownDelivered = 50
	dayFormat      = "2006-01-02"
)

// Parcel is something on its way, as mails told it.
type Parcel struct {
	ID             int64           `json:"id"`
	Shop           *string         `json:"shop"`
	Contents       *string         `json:"contents"`
	OrderNumber    *string         `json:"orderNumber"`
	Carrier        *string         `json:"carrier"`
	TrackingNumber *string         `json:"trackingNumber"`
	TrackingURL    *string         `json:"trackingUrl"`
	Status         parcel.Status   `json:"status"`
	StatusAt       time.Time       `json:"statusAt"`
	Place          *string         `json:"place"`
	ExpectedFrom   *string         `json:"expectedFrom"`
	ExpectedTo     *string         `json:"expectedTo"`
	PickupPlace    *string         `json:"pickupPlace"`
	PickupCode     *string         `json:"pickupCode"`
	PickupBy       *string         `json:"pickupBy"`
	Purchase       *ParcelPurchase `json:"purchase"`
	Events         []ParcelEvent   `json:"events"` // newest first
}

// ParcelPurchase is the purchase that a parcel belongs to.
type ParcelPurchase struct {
	ID       int64        `json:"id"`
	ShopName string       `json:"shopName"`
	At       time.Time    `json:"at"`
	Lines    []ParcelLine `json:"lines"`
}

// ParcelLine is something that was bought.
type ParcelLine struct {
	Name     string  `json:"name"`
	Variant  *string `json:"variant"`
	ImageURL *string `json:"imageUrl"`
	Quantity int64   `json:"quantity"`
}

// ParcelEvent is something that happened to a parcel. MailID is null if the mail is gone,
// or if Marc said it himself.
type ParcelEvent struct {
	At     time.Time     `json:"at"`
	Status parcel.Status `json:"status"`
	Text   string        `json:"text"`
	Place  *string       `json:"place"`
	MailID *int64        `json:"mailId"`
}

// Mail is a mail that arrived, without what it says.
type Mail struct {
	ID         int64      `json:"id"`
	From       string     `json:"from"`
	Subject    string     `json:"subject"`
	ReceivedAt time.Time  `json:"receivedAt"`
	State      string     `json:"state"`
	Summary    *string    `json:"summary"`
	Error      *string    `json:"error"`
	RetryAt    *time.Time `json:"retryAt"`
}

// MailText is a mail with what it says. "[link 1: …]" in Text is the first of Links.
type MailText struct {
	Mail
	Text  string   `json:"text"`
	Links []string `json:"links"`
	Cut   bool     `json:"cut"`
}

// Parcels is everything on the screen with parcels.
type Parcels struct {
	Parcels []Parcel `json:"parcels"` // the one last heard of first
	Mails   []Mail   `json:"mails"`   // newest first
	HasKey  bool     `json:"hasKey"`  // without a key, no mail is read
}

func showMail(m store.Mail) Mail {
	return Mail{m.ID, m.From, m.Subject, m.ReceivedAt, m.State, text(m.Summary), text(m.Error), moment(m.RetryAt)}
}

// Parcels returns the parcels that are on their way or arrived lately, and the mails.
func (a *App) Parcels(ctx context.Context) (Parcels, error) {
	out := Parcels{Parcels: []Parcel{}, Mails: []Mail{}}
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		all, err := tx.Parcels()
		if err != nil {
			return err
		}
		events, err := tx.ParcelEvents()
		if err != nil {
			return err
		}
		of := map[int64][]store.ParcelEvent{}
		for _, e := range events {
			of[e.ParcelID] = append(of[e.ParcelID], e)
		}
		purchases, err := tx.Purchases()
		if err != nil {
			return err
		}
		failed, err := tx.FailedImages()
		if err != nil {
			return err
		}
		bought := map[int64]*ParcelPurchase{}
		for _, p := range purchases {
			v := &ParcelPurchase{ID: p.ID, ShopName: p.ShopName, At: p.At, Lines: []ParcelLine{}}
			for _, l := range p.Lines {
				v.Lines = append(v.Lines, ParcelLine{l.Name, text(l.Variant), imageURL(l.ImageID, failed), l.Quantity})
			}
			bought[p.ID] = v
		}
		delivered := 0
		for _, p := range all {
			if p.Status == parcel.Delivered {
				if delivered++; delivered > shownDelivered {
					continue
				}
			}
			out.Parcels = append(out.Parcels, showParcel(p, of[p.ID], bought[p.PurchaseID]))
		}
		key, err := tx.Key(AnthropicKey)
		if err != nil {
			return err
		}
		out.HasKey = key != ""
		mails, err := tx.Mails()
		for _, m := range mails {
			out.Mails = append(out.Mails, showMail(m))
		}
		return err
	})
	return out, err
}

func showParcel(p store.Parcel, events []store.ParcelEvent, purchase *ParcelPurchase) Parcel {
	out := Parcel{
		ID: p.ID, Shop: text(p.Shop), Contents: text(p.Contents), OrderNumber: text(p.OrderNumber), Carrier: text(p.Carrier),
		TrackingNumber: text(p.TrackingNumber), TrackingURL: text(p.TrackingURL), Status: p.Status, StatusAt: p.StatusAt,
		ExpectedFrom: text(p.ExpectedFrom), ExpectedTo: text(p.ExpectedTo), PickupPlace: text(p.PickupPlace), PickupCode: text(p.PickupCode),
		PickupBy: text(p.PickupBy), Purchase: purchase, Events: []ParcelEvent{},
	}
	for _, e := range events {
		v := ParcelEvent{At: e.At, Status: e.Status, Text: e.Text, Place: text(e.Place)}
		if e.MailID != 0 {
			v.MailID = &e.MailID
		}
		if out.Place == nil {
			out.Place = v.Place
		}
		out.Events = append(out.Events, v)
	}
	return out
}

// SetParcelStatus corrects how far a parcel is. Nobody has to have written about it.
func (a *App) SetParcelStatus(ctx context.Context, id int64, status string) error {
	s := parcel.Status(status)
	if !s.Valid() {
		return invalid("There is no such status.")
	}
	return missing("The parcel", a.Store.Update(ctx, func(tx *store.Tx) error {
		p, err := tx.Parcel(id)
		if err != nil || p.Status == s {
			return err
		}
		p.Status, p.StatusAt = s, a.now()
		return errors.Join(tx.SetParcel(p), tx.AddParcelEvent(store.ParcelEvent{ParcelID: id, At: p.StatusAt, Status: s, Text: "Changed by you."}))
	}))
}

// DeleteParcel removes a parcel. A new mail about it brings it back.
func (a *App) DeleteParcel(ctx context.Context, id int64) error {
	return missing("The parcel", a.Store.Update(ctx, func(tx *store.Tx) error { return tx.DeleteParcel(id) }))
}

// Mail returns what a mail says.
func (a *App) Mail(ctx context.Context, id int64) (MailText, error) {
	var out MailText
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		m, err := tx.Mail(id)
		out = MailText{Mail: showMail(m), Text: m.Text, Links: append([]string{}, m.Links...), Cut: m.Cut}
		return err
	})
	return out, missing("The mail", err)
}

// ReceiveMail keeps a mail that was forwarded, and reads it in the background. A mail that
// arrived before is ignored.
func (a *App) ReceiveMail(ctx context.Context, raw []byte) error {
	m, err := mail.Parse(raw)
	if err != nil {
		return invalid("This is not a mail.")
	}
	now := a.now()
	if m.At.IsZero() || m.At.After(now) {
		m.At = now
	}
	err = a.Store.Update(ctx, func(tx *store.Tx) error {
		known, err := tx.AddMail(store.Mail{
			Key: m.Key, From: line(m.From, 200), Subject: line(m.Subject, 300), SentAt: m.At, ReceivedAt: now, Text: m.Text, Links: m.Links, Cut: m.Cut, State: store.MailWaiting,
		})
		if err != nil || known {
			return err
		}
		n, err := tx.MailsSince(now.Add(-mailsPer))
		if err == nil && n > maxMails {
			err = &Error{CodeRateLimited, "Too many mails arrived today."}
		}
		return err
	})
	if err == nil {
		a.readMails()
	}
	return err
}

// RetryMail reads a mail again that could not be read.
func (a *App) RetryMail(ctx context.Context, id int64) error {
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		m, err := tx.Mail(id)
		if err != nil || m.State == store.MailRead {
			return err
		}
		m.State, m.Error, m.Tries, m.RetryAt = store.MailWaiting, "", 0, time.Time{}
		return tx.SetMail(m)
	})
	if err == nil {
		a.readMails()
	}
	return missing("The mail", err)
}

// setMailKey stores the key that mails are read with. What failed may work with this one.
func (a *App) setMailKey(ctx context.Context, value string) error {
	err := a.Store.Update(ctx, func(tx *store.Tx) error { return errors.Join(tx.SetKey(AnthropicKey, value), tx.RequeueMails()) })
	if err == nil {
		a.readMails()
	}
	return err
}

func (a *App) readMails() { a.lanes.add(mailLane, false, a.readWaiting) }

// readDueMails starts reading if there is a mail to try again, or one from before a restart.
func (a *App) readDueMails(ctx context.Context) error {
	var key string
	err := a.Store.View(ctx, func(tx *store.Tx) (err error) {
		if key, err = tx.Key(AnthropicKey); err == nil && key != "" {
			_, err = tx.NextMail(a.now())
		}
		return err
	})
	if err == nil && key != "" {
		a.readMails()
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// readWaiting reads mails until none is left. They are read one at a time and in order,
// since each may be about a parcel from the one before.
func (a *App) readWaiting(ctx context.Context) {
	if a.Internet.ReadMail == nil {
		return
	}
	for ctx.Err() == nil {
		more, err := a.readNext(ctx)
		if err != nil && ctx.Err() == nil {
			a.Log.Error("a mail could not be read", "error", err)
		}
		if err != nil || !more {
			return
		}
	}
}

func (a *App) readNext(ctx context.Context) (more bool, err error) {
	var m store.Mail
	var q parcel.Question
	var key string
	err = a.Store.View(ctx, func(tx *store.Tx) (err error) {
		if m, err = tx.NextMail(a.now()); err != nil {
			return err
		}
		if key, err = tx.Key(AnthropicKey); err != nil {
			return err
		}
		q, err = a.question(tx, m)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	within, cancel := context.WithTimeout(ctx, readMailTimeout)
	defer cancel()
	answer, failure := guarded(func() (parcel.Answer, error) { return a.Internet.ReadMail(within, q) })
	if ctx.Err() != nil || errors.Is(failure, parcel.ErrNeedsKey) {
		return false, nil // the mail keeps waiting
	}
	if failure == nil {
		failure = a.Store.Update(ctx, func(tx *store.Tx) error {
			done := m
			done.State, done.Summary, done.Error, done.RetryAt = store.MailRead, line(answer.Summary, 300), "", time.Time{}
			if err := tx.SetMail(done); err != nil {
				return err
			}
			return a.follow(tx, m, q, answer)
		})
	}
	if failure == nil || errors.Is(failure, store.ErrNotFound) || ctx.Err() != nil {
		return true, nil // it was read, or deleted because it is old
	}
	// Whatever went wrong counts as a try, so that no mail is paid for without end.
	a.mailFailed(&m, failure)
	err = a.Store.Update(ctx, func(tx *store.Tx) error {
		if now, err := tx.Key(AnthropicKey); err != nil || now != key {
			return err // the next round uses the new key
		}
		return tx.SetMail(m)
	})
	if errors.Is(err, store.ErrNotFound) {
		err = nil
	}
	return true, err
}

func (a *App) mailFailed(m *store.Mail, failure error) {
	m.Tries++
	// The reason holds nothing from the mail.
	a.Log.Warn("a mail was not read", "mail", m.ID, "try", m.Tries, "error", failure)
	switch {
	case errors.Is(failure, parcel.ErrKeyRefused):
		m.State, m.Error = store.MailFailed, "Claude refused the API key. Check it in Settings."
	case errors.Is(failure, parcel.ErrUnreadable):
		m.State, m.Error = store.MailFailed, "Claude gave no usable answer. If this happens to every mail, check that your Anthropic account has credit."
	case m.Tries >= maxMailTries:
		m.State, m.Error = store.MailFailed, "Claude could not be reached."
	default:
		m.RetryAt = a.now().Add(retryMailAfter << (m.Tries - 1))
		m.Error = "Claude could not be reached. Shopcom tries again by itself."
	}
}

// question gathers what is known when a mail is read.
func (a *App) question(tx *store.Tx, m store.Mail) (parcel.Question, error) {
	day := func(t time.Time) string { return t.In(a.Location).Format(dayFormat) }
	now := a.now()
	q := parcel.Question{
		Now:  now.In(a.Location),
		Mail: parcel.Mail{From: m.From, Subject: m.Subject, At: m.SentAt.In(a.Location), Text: m.Text, Cut: m.Cut},
	}
	parcels, err := tx.Parcels()
	if err != nil {
		return q, err
	}
	for _, p := range parcels {
		if len(q.Parcels) < toldParcels && (p.Status != parcel.Delivered || now.Sub(p.StatusAt) < deliveredCounts) {
			q.Parcels = append(q.Parcels, parcel.Known{
				ID: p.ID, Shop: p.Shop, Contents: p.Contents, OrderNumber: p.OrderNumber, Carrier: p.Carrier, TrackingNumber: p.TrackingNumber, Status: p.Status, Since: day(p.CreatedAt),
			})
		}
	}
	purchases, err := tx.Purchases()
	for _, p := range purchases {
		if len(q.Purchases) < toldPurchases && now.Sub(p.At) < purchaseCounts {
			v := parcel.Purchase{ID: p.ID, Shop: p.ShopName, Day: day(p.At)}
			for _, l := range p.Lines[:min(len(p.Lines), toldItems)] {
				v.Items = append(v.Items, fullName(l.Name, l.Variant))
			}
			q.Purchases = append(q.Purchases, v)
		}
	}
	return q, err
}

// follow brings the parcels up to date with an answer. The answer is only used as far as
// it can be checked: a mail is written by a stranger, and a model can be wrong.
func (a *App) follow(tx *store.Tx, m store.Mail, q parcel.Question, answer parcel.Answer) error {
	said := codeIn(m.Subject + "\n" + m.Text + "\n" + strings.Join(m.Links, "\n"))
	for _, u := range answer.Updates[:min(len(answer.Updates), maxParcelUpdates)] {
		if !u.Status.Valid() {
			continue
		}
		quoted := func(s string) string {
			if code := codeIn(s); code == "" || !strings.Contains(said, code) {
				return ""
			}
			return line(s, 60)
		}
		u.OrderNumber, u.TrackingNumber, u.PickupCode = quoted(u.OrderNumber), quoted(u.TrackingNumber), quoted(u.PickupCode)
		if !slices.ContainsFunc(q.Parcels, func(p parcel.Known) bool { return p.ID == u.ParcelID }) {
			u.ParcelID = 0
		}
		if !slices.ContainsFunc(q.Purchases, func(p parcel.Purchase) bool { return p.ID == u.PurchaseID }) {
			u.PurchaseID = 0
		}
		p, err := a.parcelOf(tx, m, u)
		if err != nil {
			return err
		}
		if err := a.update(tx, p, m, u); err != nil {
			return err
		}
	}
	return nil
}

// codeIn is s as numbers and codes are compared: shops write them with and without spaces.
func codeIn(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// parcelOf finds the parcel that an update is about, or makes a new one, with ID 0.
func (a *App) parcelOf(tx *store.Tx, m store.Mail, u parcel.Update) (store.Parcel, error) {
	fresh := store.Parcel{Status: u.Status, StatusAt: m.SentAt, CreatedAt: m.SentAt}
	all, err := tx.Parcels()
	if err != nil {
		return fresh, err
	}
	find := func(is func(store.Parcel) bool) *store.Parcel {
		if n := slices.IndexFunc(all, is); n >= 0 {
			return &all[n]
		}
		return nil
	}
	same := func(a, b string) bool { return a != "" && codeIn(a) == codeIn(b) }
	if p := find(func(p store.Parcel) bool { return same(u.TrackingNumber, p.TrackingNumber) }); p != nil {
		return *p, nil
	}
	p := find(func(p store.Parcel) bool { return p.ID == u.ParcelID })
	if p == nil {
		p = find(func(p store.Parcel) bool {
			return same(u.OrderNumber, p.OrderNumber) && (same(u.Shop, p.Shop) || u.Shop == "" || p.Shop == "")
		})
	}
	if p == nil {
		return fresh, nil
	}
	if u.TrackingNumber != "" && p.TrackingNumber != "" {
		// Another parcel of the same order.
		fresh.Shop, fresh.OrderNumber, fresh.PurchaseID = p.Shop, p.OrderNumber, p.PurchaseID
		return fresh, nil
	}
	return *p, nil
}

// update adds what m says to p.
func (a *App) update(tx *store.Tx, p store.Parcel, m store.Mail, u parcel.Update) error {
	newer := !m.SentAt.Before(p.StatusAt)
	put := func(to *string, v string, limit int) {
		if v = line(v, limit); v != "" && (newer || *to == "") {
			*to = v
		}
	}
	put(&p.Shop, u.Shop, 80)
	put(&p.Contents, u.Contents, 200)
	put(&p.OrderNumber, u.OrderNumber, 60)
	put(&p.Carrier, u.Carrier, 60)
	put(&p.TrackingNumber, u.TrackingNumber, 60)
	put(&p.PickupPlace, u.PickupPlace, 200)
	put(&p.PickupCode, u.PickupCode, 60)
	put(&p.PickupBy, day(u.PickupBy, m.SentAt), len(dayFormat))
	if n := u.TrackingLink; n > 0 && n <= len(m.Links) {
		if link := webAddress(m.Links[n-1]); link != "" && (newer || p.TrackingURL == "") {
			p.TrackingURL = link
		}
	}
	from, to := day(u.ExpectedFrom, m.SentAt), day(u.ExpectedTo, m.SentAt)
	if to == "" || to < from {
		to = from
	}
	if from == "" {
		from = to
	}
	if from != "" && (newer || p.ExpectedFrom == "") {
		p.ExpectedFrom, p.ExpectedTo = from, to
	}
	if u.PurchaseID != 0 && p.PurchaseID == 0 {
		p.PurchaseID = u.PurchaseID
	}
	if u.Status.Replaces(p.Status, newer) {
		p.Status = u.Status
		if newer {
			p.StatusAt = m.SentAt
		}
	}
	var err error
	if p.ID == 0 {
		p.ID, err = tx.AddParcel(p)
	} else {
		err = tx.SetParcel(p)
	}
	if err != nil {
		return err
	}
	event := line(u.Event, 200)
	if event == "" {
		event = line(m.Subject, 200)
	}
	return tx.AddParcelEvent(store.ParcelEvent{ParcelID: p.ID, MailID: m.ID, At: m.SentAt, Status: u.Status, Text: event, Place: line(u.Place, 100)})
}

// day returns s if it is a day that a mail from that time can be about, and otherwise "".
func day(s string, mail time.Time) string {
	t, err := time.Parse(dayFormat, strings.TrimSpace(s))
	if err != nil || t.Before(mail.AddDate(0, -3, 0)) || t.After(mail.AddDate(1, 0, 0)) {
		return ""
	}
	return t.Format(dayFormat)
}
