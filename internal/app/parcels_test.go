package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/parcel"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// mailbox plays the model that reads mails.
type mailbox struct {
	w  *world
	n  int
	mu sync.Mutex

	asked  []parcel.Question
	answer func(parcel.Question) (parcel.Answer, error)
}

func newMailbox(t *testing.T, w *world) *mailbox {
	t.Helper()
	b := &mailbox{w: w}
	w.readMail = func(_ context.Context, q parcel.Question) (parcel.Answer, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.asked = append(b.asked, q)
		return b.answer(q)
	}
	w.restart()
	b.key("sk-ant-test-key")
	return b
}

func (b *mailbox) key(v string) {
	b.w.t.Helper()
	if err := b.w.SetKey(b.w.t.Context(), AnthropicKey, v); err != nil {
		b.w.t.Fatal(err)
	}
}

func (b *mailbox) says(fn func(parcel.Question) (parcel.Answer, error)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answer = fn
}

func (b *mailbox) questions() []parcel.Question {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]parcel.Question(nil), b.asked...)
}

// deliver hands over a mail without waiting for it to be read.
func (b *mailbox) deliver(at time.Time, text string) {
	b.w.t.Helper()
	b.n++
	raw := fmt.Sprintf("From: Shop <post@shop.example>\r\nSubject: Mail %d\r\nMessage-ID: <%d@shop.example>\r\nDate: %s\r\n\r\n%s", b.n, b.n, at.Format(time.RFC1123Z), text)
	if err := b.w.ReceiveMail(b.w.t.Context(), []byte(raw)); err != nil {
		b.w.t.Fatal(err)
	}
}

func (b *mailbox) all() Parcels {
	b.w.t.Helper()
	p, err := b.w.Parcels(b.w.t.Context())
	if err != nil {
		b.w.t.Fatal(err)
	}
	return p
}

// read hands over a mail that says u, waits for it, and returns the parcels.
func (b *mailbox) read(at time.Time, text string, u ...parcel.Update) []Parcel {
	b.w.t.Helper()
	b.says(func(parcel.Question) (parcel.Answer, error) { return parcel.Answer{Summary: "Read.", Updates: u}, nil })
	b.deliver(at, text)
	until(b.w.t, "the mail is read", func() bool { return b.all().Mails[0].State == store.MailRead })
	return b.all().Parcels
}

func TestParcelFromOrderToDoor(t *testing.T) {
	w := newWorld(t)
	b := newMailbox(t, w)
	w.proshop.put(card)
	w.add(cardLink)
	g := w.plan()
	bought, err := w.Buy(t.Context(), asOrder(g, g.Orders[0]))
	if err != nil {
		t.Fatal(err)
	}
	start := w.now().Add(-6 * time.Hour)

	ps := b.read(start, "Thanks for order 12 345-6.", parcel.Update{PurchaseID: bought.ID, Shop: "Proshop", OrderNumber: "12345-6", Status: parcel.Ordered, Event: "The order was confirmed."})
	if len(ps) != 1 || ps[0].Status != parcel.Ordered || ps[0].Purchase == nil || ps[0].Purchase.Lines[0].Name != bought.Lines[0].Name || value(ps[0].OrderNumber) != "12345-6" {
		t.Fatalf("%+v", ps)
	}
	if q := b.questions()[0]; len(q.Purchases) != 1 || q.Purchases[0].Shop != "Proshop" || len(q.Purchases[0].Items) != 1 || len(q.Parcels) != 0 {
		t.Errorf("asked: %+v", q)
	}
	// Not matched by the model, but by the number of the order.
	ps = b.read(start.Add(time.Hour), "Order 12345-6 was sent: T 100 https://gls.example/100", parcel.Update{
		Shop: "proshop", OrderNumber: "12345-6", TrackingNumber: "T100", Carrier: "GLS", TrackingLink: 1, Status: parcel.Shipped, Event: "Sent.", Place: "Aarhus", ExpectedFrom: "2026-12-28",
	})
	if len(ps) != 1 || ps[0].Status != parcel.Shipped || value(ps[0].TrackingURL) != "https://gls.example/100" || value(ps[0].Place) != "Aarhus" || value(ps[0].ExpectedTo) != "2026-12-28" {
		t.Fatalf("%+v", ps)
	}
	if q := b.questions()[1]; len(q.Parcels) != 1 || q.Parcels[0].ID != ps[0].ID || q.Parcels[0].OrderNumber != "12345-6" {
		t.Errorf("asked: %+v", q)
	}
	// The rest of the order comes in another parcel.
	ps = b.read(start.Add(2*time.Hour), "Also sent: T200", parcel.Update{ParcelID: ps[0].ID, TrackingNumber: "T200", Status: parcel.Shipped})
	if len(ps) != 2 || value(ps[0].TrackingNumber) != "T200" || value(ps[0].OrderNumber) != "12345-6" || ps[0].Purchase == nil || ps[0].Events[0].Text != "Mail 3" {
		t.Fatalf("%+v", ps)
	}
	// The mail about the first is read late, and does not take the news back.
	ps = b.read(start.Add(5*time.Hour), "T100 waits at Kiosk, code 7788", parcel.Update{TrackingNumber: "T100", Status: parcel.Ready, PickupPlace: "Kiosk", PickupCode: "7788"})
	ps = b.read(start.Add(4*time.Hour), "T100 comes today", parcel.Update{TrackingNumber: "T100", Status: parcel.OutToday, PickupPlace: "Home"})
	if p := ps[0]; value(p.TrackingNumber) != "T100" || p.Status != parcel.Ready || value(p.PickupPlace) != "Kiosk" || value(p.PickupCode) != "7788" || !p.StatusAt.Equal(start.Add(5*time.Hour)) || len(p.Events) != 4 {
		t.Fatalf("%+v", p)
	}
	if err := w.UndoPurchase(t.Context(), bought.ID); err != nil {
		t.Fatal(err)
	}
	if ps = b.all().Parcels; len(ps) != 2 || ps[0].Purchase != nil {
		t.Errorf("%+v", ps)
	}
}

// TestAnswersAreChecked has a model that makes things up, or does what a mail told it.
func TestAnswersAreChecked(t *testing.T) {
	w := newWorld(t)
	b := newMailbox(t, w)
	ps := b.read(w.now(), "Your parcel AB 12 is here.", parcel.Update{
		ParcelID: 99, PurchaseID: 99, Shop: strings.Repeat("x", 500), OrderNumber: "555", TrackingNumber: "ab12", PickupCode: "0000", TrackingLink: 4, Status: parcel.Shipped,
		ExpectedFrom: "soon", ExpectedTo: "2036-01-01", PickupBy: "2026-02-30", Event: "a\nb",
	}, parcel.Update{TrackingNumber: "ab12", Status: "lost"})
	if len(ps) != 1 {
		t.Fatalf("%+v", ps)
	}
	p := ps[0]
	if value(p.TrackingNumber) != "ab12" || p.OrderNumber != nil || p.PickupCode != nil || p.TrackingURL != nil || p.ExpectedFrom != nil || p.ExpectedTo != nil || p.PickupBy != nil ||
		p.Purchase != nil || len(*p.Shop) > 100 || p.Events[0].Text != "a b" || len(p.Events) != 1 {
		t.Errorf("%+v", p)
	}
	if ps := b.read(w.now(), "Buy more!"); len(ps) != 1 {
		t.Errorf("an advertisement made a parcel: %+v", ps)
	}
	// A date in the future would make every later mail old.
	ps = b.read(w.now().AddDate(1, 0, 0), "AB12", parcel.Update{TrackingNumber: "AB12", Status: parcel.Problem})
	if ps[0].Status != parcel.Problem || ps[0].StatusAt.After(w.now()) {
		t.Errorf("%+v", ps[0])
	}
}

func TestParcelByHand(t *testing.T) {
	w := newWorld(t)
	b := newMailbox(t, w)
	id := b.read(w.now(), "T1", parcel.Update{TrackingNumber: "T1", Status: parcel.Shipped})[0].ID
	w.pass(time.Hour)
	if err := errors.Join(w.SetParcelStatus(t.Context(), id, "delivered"), w.SetParcelStatus(t.Context(), id, "delivered")); err != nil {
		t.Fatal(err)
	}
	if p := b.all().Parcels[0]; p.Status != parcel.Delivered || len(p.Events) != 2 || p.Events[0].MailID != nil || p.Events[1].MailID == nil {
		t.Errorf("%+v", p)
	}
	if ps := b.read(w.now(), "T1", parcel.Update{TrackingNumber: "T1", Status: parcel.OutToday}); ps[0].Status != parcel.Delivered {
		t.Errorf("%+v", ps[0])
	}
	if got := code(w.SetParcelStatus(t.Context(), id, "lost")); got != CodeInvalid {
		t.Error(got)
	}
	if err := w.DeleteParcel(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{w.DeleteParcel(t.Context(), id), w.SetParcelStatus(t.Context(), id, "shipped")} {
		if code(err) != CodeNotFound {
			t.Error(err)
		}
	}
	if n := len(b.all().Parcels); n != 0 {
		t.Error(n)
	}
}

func TestMailsWaitForAKey(t *testing.T) {
	w := newWorld(t)
	b := newMailbox(t, w)
	var working string
	b.says(func(parcel.Question) (parcel.Answer, error) {
		key, err := storedKey(w)
		switch {
		case err != nil:
			return parcel.Answer{}, err
		case key == "":
			return parcel.Answer{}, parcel.ErrNeedsKey
		case key != working:
			return parcel.Answer{}, parcel.ErrKeyRefused
		}
		return parcel.Answer{Summary: "Fine."}, nil
	})
	b.key("")
	b.deliver(w.now(), "hello [x] https://a.example/confirm")
	m, err := w.Mail(t.Context(), b.all().Mails[0].ID)
	if err != nil || m.State != store.MailWaiting || m.Links[0] != "https://a.example/confirm" || !strings.Contains(m.Text, "[link 1:") {
		t.Fatalf("%+v %v", m, err)
	}
	b.key("sk-ant-wrong")
	until(t, "the mail fails", func() bool { return b.all().Mails[0].State == store.MailFailed })
	if e := value(b.all().Mails[0].Error); !strings.Contains(fmt.Sprint(e), "refused the API key") {
		t.Error(e)
	}
	b.mu.Lock()
	working = "sk-ant-right"
	b.mu.Unlock()
	b.key("sk-ant-right")
	until(t, "the mail is read", func() bool { return b.all().Mails[0].State == store.MailRead })
	if m := b.all().Mails[0]; m.Error != nil || value(m.Summary) != "Fine." {
		t.Errorf("%+v", m)
	}
	s, err := w.Settings(t.Context())
	if err != nil || !s.Keys[AnthropicKey].Set || value(s.Keys[AnthropicKey].Hint) != "…ight" {
		t.Error(s.Keys, err)
	}
}

func storedKey(w *world) (key string, err error) {
	err = w.Store.View(context.Background(), func(tx *store.Tx) (err error) {
		key, err = tx.Key(AnthropicKey)
		return err
	})
	return key, err
}

func TestFailedMailsAreTriedAgainButNotForever(t *testing.T) {
	w := newWorld(t)
	b := newMailbox(t, w)
	b.says(func(parcel.Question) (parcel.Answer, error) {
		return parcel.Answer{}, fmt.Errorf("%w: 529", parcel.ErrBusy)
	})
	b.deliver(w.now(), "hello")
	for try := 1; try < maxMailTries; try++ {
		until(t, "the mail is tried", func() bool {
			return len(b.questions()) == try && b.all().Mails[0].RetryAt != nil && b.all().Mails[0].RetryAt.After(w.now())
		})
		time.Sleep(20 * time.Millisecond) // a few looks at the clock
		if n := len(b.questions()); n != try {
			t.Fatalf("tried %d times", n)
		}
		if try == 2 {
			w.restart()
		}
		w.pass(retryMailAfter << (try - 1))
	}
	until(t, "it is given up", func() bool { return b.all().Mails[0].State == store.MailFailed })
	if n := len(b.questions()); n != maxMailTries {
		t.Errorf("tried %d times", n)
	}
	b.says(func(parcel.Question) (parcel.Answer, error) { panic("a bug") })
	id := b.all().Mails[0].ID
	if err := w.RetryMail(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	until(t, "the crash counts as a try", func() bool { return b.all().Mails[0].RetryAt != nil })
	b.says(func(parcel.Question) (parcel.Answer, error) { return parcel.Answer{}, parcel.ErrUnreadable })
	if err := w.RetryMail(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	until(t, "it is not tried again", func() bool { return b.all().Mails[0].State == store.MailFailed })
	if got := code(w.RetryMail(t.Context(), 999)); got != CodeNotFound {
		t.Error(got)
	}
}

func TestMailLimits(t *testing.T) {
	w := newWorld(t)
	b := newMailbox(t, w)
	b.key("")
	b.says(func(parcel.Question) (parcel.Answer, error) { return parcel.Answer{}, parcel.ErrNeedsKey })
	for range maxMails {
		b.deliver(w.now(), "x")
	}
	raw := []byte("From: a@b.example\r\nMessage-ID: <1@shop.example>\r\n\r\nx")
	if err := w.ReceiveMail(t.Context(), raw); err != nil {
		t.Errorf("a mail that is known: %v", err)
	}
	next := []byte("From: a@b.example\r\n\r\nx")
	if got := code(w.ReceiveMail(t.Context(), next)); got != CodeRateLimited {
		t.Error(got)
	}
	if n := len(b.all().Mails); n != maxMails {
		t.Errorf("%d mails", n)
	}
	if got := code(w.ReceiveMail(t.Context(), []byte("nonsense"))); got != CodeInvalid {
		t.Error(got)
	}
	w.pass(mailsPer + time.Minute)
	if err := w.ReceiveMail(t.Context(), next); err != nil {
		t.Error(err)
	}
	w.pass(keepMails + time.Minute)
	until(t, "a refresh deletes old mails", func() bool {
		// One that started before the clock moved counts from then, so ask until it is done.
		if _, err := w.RefreshAll(t.Context()); err != nil {
			t.Fatal(err)
		}
		return len(b.all().Mails) == 0
	})
}

func TestAddWithProjectAndBuyer(t *testing.T) {
	w := newWorld(t)
	w.proshop.put(card)
	p, _, err := w.AddProject(t.Context(), "Desk")
	if err != nil {
		t.Fatal(err)
	}
	link := NewItem{URL: cardLink, Buyer: ptr(store.Company), ProjectID: p.ID, Notes: "for Bo"}
	for _, n := range []NewItem{link, {Name: "A lamp", Buyer: link.Buyer, ProjectID: p.ID, Notes: "for Bo"}} {
		i, created, err := w.Add(t.Context(), n)
		if err != nil || !created || i.Buyer != store.Company || i.Project == nil || i.Project.Name != "Desk" || i.Notes != "for Bo" {
			t.Errorf("%+v %v %v", i.ItemSummary, created, err)
		}
	}
	for _, n := range []NewItem{{Name: "x", ProjectID: 99}, {Name: "x", Buyer: ptr("nobody")}} {
		if _, _, err := w.Add(t.Context(), n); code(err) != CodeInvalid {
			t.Error(err)
		}
	}
}
