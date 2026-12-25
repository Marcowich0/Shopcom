package app

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// NewOffer is another place to buy an item. With only URL set, the page is read;
// otherwise everything is as typed.
type NewOffer struct {
	URL              string
	ShopID, ShopName string
	PriceDKK         *int64
	ShippingDKK      *int64
	Stock            *string
}

// AddOffer adds an offer to an item. Marc says it is the same product, so it is not
// compared.
func (a *App) AddOffer(ctx context.Context, itemID int64, n NewOffer) (Item, error) {
	var u *url.URL
	var err error
	if n.URL != "" {
		if u, err = parseLink(n.URL); err != nil {
			return Item{}, err
		}
	}
	if n.PriceDKK == nil && n.ShopID == "" && n.ShopName == "" {
		if u == nil {
			return Item{}, invalid("A link is needed, or a shop and a price.")
		}
		return a.addOfferLink(ctx, itemID, u)
	}
	if n.PriceDKK == nil {
		return Item{}, invalid("A price is needed.")
	}
	h := handOffer{ShopID: n.ShopID, ShopName: n.ShopName, URL: u, PriceDKK: n.PriceDKK, ShippingDKK: n.ShippingDKK, Stock: n.Stock}
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		i, err := tx.ActiveItem(itemID)
		if err != nil {
			return 0, err
		}
		c, err := a.handShop(tx, &h)
		if err != nil {
			return 0, err
		}
		if err := sameGroup(i, groupOf(c)); err != nil {
			return 0, err
		}
		return itemID, a.saveHandOffer(tx, itemID, h)
	})
	return item, missing("The item", err)
}

func (a *App) addOfferLink(ctx context.Context, itemID int64, u *url.URL) (Item, error) {
	if _, err := a.Item(ctx, itemID); err != nil {
		return Item{}, err
	}
	ctx, done := a.keepGoing(ctx)
	defer done()
	defer a.adding.lock(u.String())()
	r, failure := a.read(ctx, u, readTimeout)
	if ctx.Err() != nil {
		return Item{}, errStopping
	}
	if !r.usable() {
		if err := a.noteShopNow(ctx, r.shopID, failure); err != nil {
			return Item{}, err
		}
		return Item{}, failure.asError()
	}
	if len(r.product.Variants) > 0 {
		return Item{}, invalid("This product comes in several variants. Choose one at the shop and paste its link.")
	}
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		i, err := tx.ActiveItem(itemID)
		if err != nil {
			return 0, err
		}
		if err := sameGroup(i, r.group); err != nil {
			return 0, err
		}
		if err := errors.Join(tx.AddShop(r.shopID, r.shopName), noteShop(tx, r.shopID, failure)); err != nil {
			return 0, err
		}
		_, err = a.attach(tx, itemID, r, u.String(), failure)
		return itemID, err
	})
	return item, missing("The item", err)
}

// groupOf returns the group of a shop, which has no connector if c is nil.
func groupOf(c shop.Connector) shop.Group {
	if c == nil {
		return shop.GroupCompare
	}
	return c.Group()
}

// sameGroup refuses an offer from a shop whose products are planned apart from i.
func sameGroup(i store.Item, g shop.Group) error {
	if i.Group != g {
		return invalid("This shop is not compared with the shops of this item. Add the product as an item of its own.")
	}
	return nil
}

// handOffer is an offer that Marc typed.
type handOffer struct {
	ShopID, ShopName string
	URL              *url.URL
	PriceDKK         *int64
	ShippingDKK      *int64
	Stock            *string
}

// handShop finds or makes the shop of h and sets h.ShopID. It returns the connector of
// the shop, or nil if it has none.
func (a *App) handShop(tx *store.Tx, h *handOffer) (shop.Connector, error) {
	h.ShopName = line(h.ShopName, 100)
	switch {
	case h.ShopID != "":
		if _, err := tx.Shop(h.ShopID); err != nil {
			return nil, missing("The shop", err)
		}
	case h.URL != nil && !a.generic(h.URL):
		c := a.Internet.Shops.For(h.URL)
		h.ShopID = c.ID()
	case h.ShopName != "":
		shops, err := tx.Shops()
		if err != nil {
			return nil, err
		}
		for _, s := range shops {
			if strings.EqualFold(s.Name, h.ShopName) {
				h.ShopID = s.ID
			}
		}
		if h.ShopID == "" {
			h.ShopID = slug(h.ShopName)
			if h.URL != nil {
				// The ID that a link to this shop gives, so that both are one shop.
				h.ShopID = generic.ShopID(h.URL)
			}
			if err := tx.AddShop(h.ShopID, h.ShopName); err != nil {
				return nil, err
			}
		}
	case h.URL != nil:
		id, name := shopOf(nil, "", h.URL)
		if err := tx.AddShop(id, name); err != nil {
			return nil, err
		}
		h.ShopID = id
	default:
		return nil, invalid("Which shop is it?")
	}
	return a.Internet.Shops.ByID(h.ShopID), nil
}

// generic reports whether the shop behind u has no connector of its own.
func (a *App) generic(u *url.URL) bool {
	c := a.Internet.Shops.For(u)
	return c == nil || c.ID() == generic.ID
}

// namePrefix starts the ID of a shop that is only known by name.
const namePrefix = "shop:"

// slug makes an ID for a shop that is only known by name.
func slug(name string) string {
	return namePrefix + strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '-'
	}, strings.ToLower(name))
}

// saveHandOffer stores h, or updates the offer it repeats.
func (a *App) saveHandOffer(tx *store.Tx, itemID int64, h handOffer) error {
	pr := a.pricer()
	i, err := tx.ActiveItem(itemID)
	if err != nil {
		return err
	}
	o := store.Offer{
		ItemID: itemID, ShopID: h.ShopID, Name: i.Name, Brand: i.Brand, State: store.Accepted, Source: store.FromHand,
		MatchReason: reasonYou, VATIncluded: true, Stock: shop.StockUnknown, CreatedAt: pr.now,
	}
	if h.URL != nil {
		o.URL, o.Link = h.URL.String(), h.URL.String()
	}
	offers, err := tx.OffersOf(itemID)
	if err != nil {
		return err
	}
	for _, known := range offers {
		if known.ShopID == o.ShopID && known.URL == o.URL && known.Variant == "" {
			o = known
			o.State = store.Accepted
			break
		}
	}
	if h.PriceDKK != nil {
		if err := setManualPrice(&o, *h.PriceDKK, pr.now); err != nil {
			return err
		}
	}
	if h.ShippingDKK != nil {
		if err := checkAmount(*h.ShippingDKK); err != nil {
			return err
		}
		o.ManualShipping = h.ShippingDKK
	}
	if h.Stock != nil {
		if err := setManualStock(&o, *h.Stock); err != nil {
			return err
		}
	}
	if o.ID == 0 {
		err = pr.insert(tx, &o)
	} else {
		err = errors.Join(tx.UpdateOffer(o), pr.record(tx, o))
	}
	return errors.Join(err, tx.SetAnswer(o, true))
}

func checkAmount(v int64) error {
	if v < 0 || v > maxPrice {
		return invalid("The amount must be between 0 and 10.000.000 kr.")
	}
	return nil
}

func setManualPrice(o *store.Offer, v int64, now time.Time) error {
	if v == 0 {
		return invalid("The price must be more than 0 kr.")
	}
	if err := checkAmount(v); err != nil {
		return err
	}
	o.ManualPrice, o.ManualAt, o.PriceDeclined = &v, now, false
	return nil
}

func setManualStock(o *store.Offer, s string) error {
	switch v := shop.Stock(s); v {
	case shop.StockIn, shop.StockOut, shop.StockUnknown:
		o.Stock, o.ManualStock = v, true
		return nil
	}
	return invalid("The stock must be in_stock, out_of_stock or unknown.")
}

// Value is a field in a change: whether it was sent, and what it is. Nil clears it.
type Value[T any] struct {
	Set bool
	V   *T
}

// OfferChange holds the fields of an offer to change.
type OfferChange struct {
	State       *string
	PriceDKK    Value[int64] // nil drops Marc's price
	ShippingDKK Value[int64] // nil drops Marc's amount
	Stock       *string
	// UseFoundPrice answers the question whether the price the shop shows should
	// replace Marc's own. After no, it is not asked again until the shop's price
	// changes.
	UseFoundPrice *bool
	// Automatic drops Marc's price.
	Automatic *bool
}

// ChangeOffer edits an offer, or answers whether it is the same product.
func (a *App) ChangeOffer(ctx context.Context, id int64, c OfferChange) (Item, error) {
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		o, err := tx.ActiveOffer(id)
		if err != nil {
			return 0, err
		}
		pr := a.pricer()
		if c.PriceDKK.Set {
			if c.PriceDKK.V == nil {
				dropManualPrice(&o)
			} else if err := setManualPrice(&o, *c.PriceDKK.V, pr.now); err != nil {
				return 0, err
			}
		}
		if c.Automatic != nil && *c.Automatic {
			dropManualPrice(&o)
		}
		if c.UseFoundPrice != nil {
			if *c.UseFoundPrice {
				if o.Price == nil {
					return 0, &Error{CodeConflict, "The shop shows no price."}
				}
				dropManualPrice(&o)
			} else {
				o.PriceDeclined = true
			}
		}
		if c.ShippingDKK.Set {
			if v := c.ShippingDKK.V; v != nil {
				if err := checkAmount(*v); err != nil {
					return 0, err
				}
			}
			o.ManualShipping = c.ShippingDKK.V
		}
		if c.Stock != nil {
			if err := setManualStock(&o, *c.Stock); err != nil {
				return 0, err
			}
		}
		if c.State == nil || *c.State == o.State {
			if c.State != nil && *c.State != store.Suggested {
				if err := tx.SetAnswer(o, *c.State == store.Accepted); err != nil {
					return 0, err
				}
			}
			return o.ItemID, errors.Join(tx.UpdateOffer(o), pr.record(tx, o))
		}
		if o.State, err = offerState(*c.State); err != nil {
			return 0, err
		}
		if err := errors.Join(tx.UpdateOffer(o), pr.record(tx, o)); err != nil {
			return 0, err
		}
		return o.ItemID, a.answer(tx, o)
	})
	return item, missing("The offer", err)
}

func offerState(s string) (string, error) {
	if s != store.Accepted && s != store.Rejected && s != store.Suggested {
		return "", invalid("The state must be accepted, rejected or suggested.")
	}
	return s, nil
}

func dropManualPrice(o *store.Offer) {
	o.ManualPrice, o.ManualAt, o.PriceDeclined = nil, time.Time{}, false
}

// answer remembers what Marc said about o, which already has the new state, and uses
// it.
func (a *App) answer(tx *store.Tx, o store.Offer) error {
	switch o.State {
	case store.Accepted:
		return errors.Join(tx.SetAnswer(o, true), a.settle(tx, o.ItemID))
	case store.Suggested:
		// Marc takes back an answer; the question is open again.
		return errors.Join(tx.ForgetAnswer(o), a.forget(tx, o))
	}
	return errors.Join(tx.SetAnswer(o, false), a.forget(tx, o))
}

// forget drops what the item learned from o, which is no longer accepted or no longer
// there. What was found with it is judged and searched for again.
func (a *App) forget(tx *store.Tx, o store.Offer) error {
	i, err := tx.ActiveItem(o.ItemID)
	if err != nil || !learnedFrom(i, o.ID) {
		return err
	}
	unlearn(&i)
	if _, err := a.judge(tx, &i); err != nil {
		return err
	}
	return a.queueSearches(tx, i)
}

// DeleteOffer removes an offer. If the app found it, it is not suggested again.
func (a *App) DeleteOffer(ctx context.Context, id int64) (Item, error) {
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		o, err := tx.ActiveOffer(id)
		if err != nil {
			return 0, err
		}
		return o.ItemID, errors.Join(tx.SetAnswer(o, false), tx.DeleteOffer(id), a.forget(tx, o))
	})
	return item, missing("The offer", err)
}
