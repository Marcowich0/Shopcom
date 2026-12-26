package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	// shareFor is how long a shared order can be seen.
	shareFor = 30 * 24 * time.Hour

	sharePath      = "/o/"          // the page for the person who gets the link
	shareImagePath = "/api/shared/" // followed by the token, "/images/" and the line
)

// Share is an order that Marc has shared, as he sees it.
type Share struct {
	ID        int64     `json:"id"`
	Path      string    `json:"path"`
	ShopName  string    `json:"shopName"`
	LineCount int       `json:"lineCount"`
	TotalDKK  int64     `json:"totalDkk"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// SharedOrder is what a stranger with the link sees. Everything in it is public: it must
// never hold an ID, a note, a project or anything else about the list.
type SharedOrder struct {
	ShopName         string       `json:"shopName"`
	Lines            []SharedLine `json:"lines"`
	ItemsDKK         int64        `json:"itemsDkk"`
	ShippingDKK      int64        `json:"shippingDkk"`
	ShippingEstimate bool         `json:"shippingEstimate"`
	TotalDKK         int64        `json:"totalDkk"`
	SharedAt         time.Time    `json:"sharedAt"`
	ExpiresAt        time.Time    `json:"expiresAt"`
}

// SharedLine is one product to buy.
type SharedLine struct {
	Name     string  `json:"name"`
	Variant  *string `json:"variant"`
	ImageURL *string `json:"imageUrl"`
	URL      *string `json:"url"`
	Quantity int64   `json:"quantity"`
	UnitDKK  int64   `json:"unitDkk"`
	TotalDKK int64   `json:"totalDkk"`
	Estimate bool    `json:"estimate"`
}

func showShare(s store.Share) Share {
	out := Share{ID: s.ID, Path: sharePath + s.Token, ShopName: s.ShopName, LineCount: len(s.Lines), TotalDKK: s.Shipping, CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt}
	for _, l := range s.Lines {
		out.TotalDKK += l.UnitPrice * l.Quantity
	}
	return out
}

// Share makes a link to an order in the plan. Like Buy, it changes nothing and returns
// CodeConflict if the order is no longer what the plan says. An order that is shared
// again as it was keeps its link, which then lasts longer.
func (a *App) Share(ctx context.Context, order Order) (Share, error) {
	if err := order.check(); err != nil {
		return Share{}, err
	}
	now := a.now()
	s := store.Share{Token: rand.Text(), CreatedAt: now, ExpiresAt: now.Add(shareFor)} // 130 random bits
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		p, unsure, err := a.purchase(tx, order)
		if errors.Is(err, store.ErrNotFound) {
			return errOtherPlan
		}
		if err != nil {
			return err
		}
		s.ShopName, s.Shipping, s.ShippingEstimate = p.ShopName, p.Shipping, unsure.shipping
		for n, l := range p.Lines {
			s.Lines = append(s.Lines, store.ShareLine{
				Name: l.Name, Variant: l.Variant, ImageID: l.ImageID, URL: webAddress(l.URL), Quantity: l.Quantity, UnitPrice: l.UnitPrice, Estimate: unsure.lines[n],
			})
		}
		if err := tx.DeleteOldShares(now); err != nil {
			return err
		}
		shares, err := tx.Shares(now)
		if err != nil {
			return err
		}
		for _, old := range shares {
			if sameShare(old, s) {
				s.ID, s.Token = old.ID, old.Token
				return tx.RenewShare(s.ID, s.CreatedAt, s.ExpiresAt)
			}
		}
		s.ID, err = tx.AddShare(s)
		return err
	})
	if err != nil {
		return Share{}, err
	}
	for _, l := range s.Lines {
		a.prefetchImage(l.ImageID)
	}
	return showShare(s), nil
}

func sameShare(a, b store.Share) bool {
	return a.ShopName == b.ShopName && a.Shipping == b.Shipping && a.ShippingEstimate == b.ShippingEstimate &&
		slices.EqualFunc(a.Lines, b.Lines, func(x, y store.ShareLine) bool {
			x.ShareID, y.ShareID = 0, 0
			return x == y
		})
}

// Shares returns the orders that are shared now, newest first.
func (a *App) Shares(ctx context.Context) ([]Share, error) {
	out := []Share{}
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		shares, err := tx.Shares(a.now())
		for _, s := range shares {
			out = append(out, showShare(s))
		}
		return err
	})
	return out, err
}

// StopSharing makes a link useless at once.
func (a *App) StopSharing(ctx context.Context, id int64) error {
	return missing("The shared order", a.Store.Update(ctx, func(tx *store.Tx) error { return tx.DeleteShare(id) }))
}

// errNoShare is the same for a link that never existed, has expired or was stopped.
var errNoShare = &Error{CodeNotFound, "This link doesn't work any more."}

// SharedOrder returns what is behind a link.
func (a *App) SharedOrder(ctx context.Context, token string) (SharedOrder, error) {
	s, failed, err := a.shared(ctx, token)
	if err != nil {
		return SharedOrder{}, err
	}
	out := SharedOrder{ShopName: s.ShopName, Lines: []SharedLine{}, ShippingDKK: s.Shipping, ShippingEstimate: s.ShippingEstimate, SharedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt}
	for n, l := range s.Lines {
		line := SharedLine{Name: l.Name, Variant: text(l.Variant), URL: text(l.URL), Quantity: l.Quantity, UnitDKK: l.UnitPrice, TotalDKK: l.UnitPrice * l.Quantity, Estimate: l.Estimate}
		if l.ImageID != 0 && !failed[l.ImageID] {
			// Not the picture's own ID, which would lead to other pictures.
			line.ImageURL = text(fmt.Sprintf("%s%s/images/%d", shareImagePath, s.Token, n))
		}
		out.ItemsDKK += line.TotalDKK
		out.Lines = append(out.Lines, line)
	}
	out.TotalDKK = out.ItemsDKK + out.ShippingDKK
	return out, nil
}

// SharedImage returns the picture of one line, as Image does.
func (a *App) SharedImage(ctx context.Context, token string, line int) (contentType string, data []byte, err error) {
	s, _, err := a.shared(ctx, token)
	if err != nil {
		return "", nil, err
	}
	if line < 0 || line >= len(s.Lines) || s.Lines[line].ImageID == 0 {
		return "", nil, &Error{CodeNotFound, "The picture was not found."}
	}
	return a.Image(ctx, s.Lines[line].ImageID)
}

func (a *App) shared(ctx context.Context, token string) (s store.Share, failed map[int64]bool, err error) {
	err = a.Store.View(ctx, func(tx *store.Tx) (err error) {
		if s, err = tx.ShareWith(token, a.now()); err == nil {
			failed, err = tx.FailedImages()
		}
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		err = errNoShare
	}
	return s, failed, err
}
