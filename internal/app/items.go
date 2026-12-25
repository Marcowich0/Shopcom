package app

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/store"
)

// Priorities.
const (
	Now   = "now"
	Later = "later"
)

const reasonYou = "Added by you"

// Items returns everything on the list, newest first.
func (a *App) Items(ctx context.Context) ([]ItemSummary, error) {
	out := []ItemSummary{}
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		l, err := a.load(tx)
		if err != nil {
			return err
		}
		for _, i := range l.items {
			out = append(out, l.summary(i))
		}
		return nil
	})
	return out, err
}

// Item returns one item on the list with everything about it.
func (a *App) Item(ctx context.Context, id int64) (Item, error) {
	var out Item
	err := a.Store.View(ctx, func(tx *store.Tx) (err error) {
		out, err = a.item(tx, id)
		return err
	})
	return out, missing("The item", err)
}

// afterwards runs fn in a transaction, starts the searches it queued for the item it
// returns, and returns that item.
func (a *App) afterwards(ctx context.Context, fn func(tx *store.Tx) (itemID int64, err error)) (Item, error) {
	var out Item
	var i store.Item
	err := a.Store.Update(ctx, func(tx *store.Tx) error {
		id, err := fn(tx)
		if err != nil {
			return err
		}
		if i, err = tx.ActiveItem(id); err != nil {
			return err
		}
		out, err = a.item(tx, id)
		return err
	})
	if err != nil {
		return Item{}, err
	}
	a.prefetchImage(i.ImageID)
	for _, s := range out.SearchedShops {
		if s.Result == store.Searching {
			err = a.startSearches(ctx, out.ID)
			break
		}
	}
	return out, err
}

// NewItem is an item to add. Either only URL is set, or at least Name.
type NewItem struct {
	URL              string
	Name             string
	Brand, EAN, MPN  string
	ImageURL         string
	ShopID, ShopName string
	PriceDKK         *int64
	ShippingDKK      *int64
	Quantity         *int64
	Priority         *string
	Notes            string
}

// Add puts an item on the list. If its link is already on the list, or the link turns
// out to be the same product as an item on the list, created is false and that item is
// returned.
func (a *App) Add(ctx context.Context, n NewItem) (item Item, created bool, err error) {
	i := store.Item{Status: store.Active, Priority: Now, Quantity: 1, Group: shop.GroupCompare, CreatedAt: a.now()}
	if n.Quantity != nil {
		if i.Quantity, err = quantity(*n.Quantity); err != nil {
			return Item{}, false, err
		}
	}
	if n.Priority != nil {
		if i.Priority, err = priority(*n.Priority); err != nil {
			return Item{}, false, err
		}
	}
	if n.Name != "" {
		return a.addByHand(ctx, i, n)
	}
	return a.addLink(ctx, i, n.URL)
}

func (a *App) addLink(ctx context.Context, i store.Item, link string) (item Item, created bool, err error) {
	u, err := parseLink(link)
	if err != nil {
		return Item{}, false, err
	}
	ctx, done := a.keepGoing(ctx)
	defer done()
	// Sharing twice, or a double click, reads the page once.
	defer a.adding.lock(u.String())()
	if item, err := a.withLink(ctx, u); err == nil || !errors.Is(err, store.ErrNotFound) {
		return item, false, err
	}

	r, failure := a.read(ctx, u, readTimeout)
	if ctx.Err() != nil {
		return Item{}, false, errStopping
	}
	if !r.usable() {
		if err := a.noteShopNow(ctx, r.shopID, failure); err != nil {
			return Item{}, false, err
		}
		return Item{}, false, failure.asError()
	}
	i.Group = r.group
	item, err = a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		if err := errors.Join(tx.AddShop(r.shopID, r.shopName), noteShop(tx, r.shopID, failure)); err != nil {
			return 0, err
		}
		id, err := a.sameItem(tx, r)
		if err != nil {
			return 0, err
		}
		if id != 0 {
			return id, a.attach(tx, id, r, u.String(), failure)
		}
		created = true
		return a.create(tx, i, r, u.String(), failure)
	})
	return item, created, err
}

var errStopping = &Error{CodeUnreachable, "Shopcom is restarting. Try again in a moment."}

// keepGoing returns a context that only ends when the app stops. A phone that loses its
// connection right after sharing a link should still find the item on the list.
func (a *App) keepGoing(ctx context.Context) (_ context.Context, done func()) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(a.ctx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (a *App) noteShopNow(ctx context.Context, shopID string, p *problem) error {
	return a.Store.Update(ctx, func(tx *store.Tx) error { return noteShop(tx, shopID, p) })
}

// withLink returns the item that has u as the link of an accepted offer. A link to a
// product where Marc has since chosen a variant is not on the list: he may want another
// colour of the same thing.
func (a *App) withLink(ctx context.Context, u *url.URL) (Item, error) {
	var out Item
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		offers, err := tx.ActiveOffers()
		if err != nil {
			return err
		}
		for _, o := range offers {
			ownLink := o.VariantID == "" || o.URL != o.Link
			if o.State == store.Accepted && (o.URL == u.String() && ownLink || o.Link == u.String() && o.VariantID == "") {
				out, err = a.item(tx, o.ItemID)
				return err
			}
		}
		return store.ErrNotFound
	})
	return out, err
}

// sameItem returns the item on the list that is the product in r, or 0.
func (a *App) sameItem(tx *store.Tx, r reading) (int64, error) {
	offers, err := tx.ActiveOffers()
	if err != nil {
		return 0, err
	}
	for _, o := range offers {
		if o.State != store.Accepted || o.ShopID != r.shopID || o.URL != r.product.URL {
			continue
		}
		if o.Variant == r.product.Variant && (len(r.product.Variants) == 0 || o.VariantID == "") {
			return o.ItemID, nil
		}
	}
	if r.group != shop.GroupCompare || len(r.product.Variants) > 0 {
		return 0, nil
	}
	items, err := tx.ActiveItems()
	if err != nil {
		return 0, err
	}
	for _, i := range items {
		if i.Group == shop.GroupCompare && !i.NeedsChoice && match.Compare(query(i), r.product).Verdict == match.Same {
			return i.ID, nil
		}
	}
	return 0, nil
}

// create makes a new item out of r.
func (a *App) create(tx *store.Tx, i store.Item, r reading, link string, failure *problem) (int64, error) {
	p := r.product
	i.Name, i.Brand, i.MPN = p.Name, p.Brand, p.MPN
	i.NeedsChoice = len(p.Variants) > 0
	if realBarcode(p.EAN) {
		i.EAN = p.EAN
	}
	if p.Image != "" {
		id, err := tx.ImageFor(p.Image)
		if err != nil {
			return 0, err
		}
		i.ImageID = id
	}
	id, err := tx.InsertItem(i)
	if err != nil {
		return 0, err
	}
	i.ID = id
	if err := a.saveVariants(tx, id, p); err != nil {
		return 0, err
	}
	if err := a.attach(tx, id, r, link, failure); err != nil {
		return 0, err
	}
	return id, a.queueSearches(tx, i)
}

// attach adds the product in r, which Marc says is the item, to the item.
func (a *App) attach(tx *store.Tx, itemID int64, r reading, link string, failure *problem) error {
	pr := a.pricer()
	o, err := a.newOffer(tx, itemID, r, link, pr.now)
	if err != nil {
		return err
	}
	o.MatchReason = reasonYou
	if failure != nil {
		o.Error, o.ErrorCode = failure.message, failure.code
	}
	offers, err := tx.OffersOf(itemID)
	if err != nil {
		return err
	}
	if known := find(offers, o.ShopID, o.URL, o.Variant); known != nil {
		if err := apply(tx, known, r.product, r.partial, pr.now); err != nil {
			return err
		}
		known.State, known.Link, known.MatchReason = store.Accepted, link, reasonYou
		known.CheckedAt, known.Error, known.ErrorCode = o.CheckedAt, o.Error, o.ErrorCode
		err = errors.Join(tx.UpdateOffer(*known), pr.record(tx, *known))
		o = *known
	} else {
		err = pr.insert(tx, &o)
	}
	if err != nil {
		return err
	}
	if err := tx.SetAnswer(o, true); err != nil {
		return err
	}
	return a.settle(tx, itemID)
}

// settle uses what is now known about an item: it judges the suggestions again, and
// if there is a new code, searches the shops where the item was not found.
func (a *App) settle(tx *store.Tx, itemID int64) error {
	i, err := tx.ActiveItem(itemID)
	if err != nil {
		return err
	}
	learned, err := a.judge(tx, &i)
	if err != nil || !learned {
		return err
	}
	return a.queueUnmatched(tx, i)
}

func (a *App) saveVariants(tx *store.Tx, itemID int64, p shop.Product) error {
	if len(p.Variants) == 0 {
		return nil
	}
	vs := make([]store.Variant, len(p.Variants))
	for n, v := range p.Variants {
		vs[n] = store.Variant{ID: v.ID, Name: v.Name, URL: v.URL, Price: v.Price, VATIncluded: p.VATIncluded, Stock: v.Stock, EAN: v.EAN, MPN: v.MPN}
		if v.Image != "" {
			id, err := tx.ImageFor(v.Image)
			if err != nil {
				return err
			}
			vs[n].ImageID = id
		}
	}
	return tx.SetVariants(itemID, vs)
}

func (a *App) addByHand(ctx context.Context, i store.Item, n NewItem) (item Item, created bool, err error) {
	if i.Name, err = name(n.Name); err != nil {
		return Item{}, false, err
	}
	if i.EAN, err = barcode(n.EAN); err != nil {
		return Item{}, false, err
	}
	if i.Notes, err = notes(n.Notes); err != nil {
		return Item{}, false, err
	}
	i.Brand, i.MPN = line(n.Brand, 100), line(n.MPN, 100)

	var u *url.URL
	if n.URL != "" {
		if u, err = parseLink(n.URL); err != nil {
			return Item{}, false, err
		}
		defer a.adding.lock(u.String())()
		if item, err := a.withLink(ctx, u); err == nil || !errors.Is(err, store.ErrNotFound) {
			return item, false, err
		}
	}
	item, err = a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		if i.ImageID, err = typedImage(tx, n.ImageURL); err != nil {
			return 0, err
		}
		h := handOffer{ShopID: n.ShopID, ShopName: n.ShopName, URL: u, PriceDKK: n.PriceDKK, ShippingDKK: n.ShippingDKK}
		withOffer := n.ShopID != "" || n.ShopName != "" || u != nil || n.PriceDKK != nil
		if withOffer {
			c, err := a.handShop(tx, &h)
			if err != nil {
				return 0, err
			}
			if c != nil {
				i.Group = c.Group()
			}
		}
		if i.ID, err = tx.InsertItem(i); err != nil {
			return 0, err
		}
		if withOffer {
			if err := a.saveHandOffer(tx, i.ID, h); err != nil {
				return 0, err
			}
		}
		return i.ID, a.queueSearches(tx, i)
	})
	return item, err == nil, err
}

// typedImage returns the picture for an address Marc typed. Shopcom's own address of a
// picture works too, so a form can send back what it was given.
func typedImage(tx *store.Tx, s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if own, ok := strings.CutPrefix(s, imagePath); ok {
		id, err := strconv.ParseInt(own, 10, 64)
		if err == nil {
			_, err = tx.Image(id)
		}
		if err != nil {
			return 0, invalid("The picture was not found.")
		}
		return id, nil
	}
	if webAddress(s) == "" {
		return 0, invalid("The picture must be a web address.")
	}
	return tx.ImageFor(s)
}

func name(s string) (string, error) {
	if s = line(s, maxName); s == "" {
		return "", invalid("A name is needed.")
	}
	return s, nil
}

func barcode(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	d := digits(strings.TrimSpace(s))
	if d == "" {
		return "", invalid("A barcode (EAN) has 8 to 14 digits.")
	}
	return d, nil
}

func notes(s string) (string, error) {
	if len([]rune(s)) > maxNotes {
		return "", invalid("Notes can be at most %d characters.", maxNotes)
	}
	return strings.ToValidUTF8(s, ""), nil
}

func quantity(n int64) (int64, error) {
	if n < 1 || n > maxQuantity {
		return 0, invalid("The quantity must be between 1 and %d.", maxQuantity)
	}
	return n, nil
}

func priority(s string) (string, error) {
	if s != Now && s != Later {
		return "", invalid("The priority must be now or later.")
	}
	return s, nil
}

// ItemChange holds the fields to change. Nil fields stay as they are.
type ItemChange struct {
	Name, Brand, EAN, MPN, ImageURL, Priority, Notes *string
	Quantity                                         *int64
}

// ChangeItem edits an item. New codes make the app search again.
func (a *App) ChangeItem(ctx context.Context, id int64, c ItemChange) (Item, error) {
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		i, err := tx.ActiveItem(id)
		if err != nil {
			return 0, err
		}
		before := query(i)
		set := func(dst *string, v *string, check func(string) (string, error)) {
			if v != nil && err == nil {
				*dst, err = check(*v)
			}
		}
		short := func(s string) (string, error) { return line(s, 100), nil }
		set(&i.Name, c.Name, name)
		set(&i.Brand, c.Brand, short)
		set(&i.EAN, c.EAN, barcode)
		set(&i.MPN, c.MPN, short)
		set(&i.Priority, c.Priority, priority)
		set(&i.Notes, c.Notes, notes)
		if c.Quantity != nil && err == nil {
			i.Quantity, err = quantity(*c.Quantity)
		}
		if c.ImageURL != nil && err == nil {
			i.ImageID, err = typedImage(tx, *c.ImageURL)
		}
		if err != nil {
			return 0, err
		}
		if i.EAN != before.EAN {
			i.EANOffer = 0
		}
		if i.MPN != before.MPN {
			i.MPNOffer = 0
		}
		if err := tx.UpdateItem(i); err != nil {
			return 0, err
		}
		if i.EAN == before.EAN && i.MPN == before.MPN && i.Brand == before.Brand {
			return id, nil
		}
		// What Marc typed goes first: an empty field stays empty until the new
		// search fills it, so clearing a wrong code works.
		if err := a.rejudgeAll(tx, i); err != nil {
			return 0, err
		}
		return id, a.queueSearches(tx, i)
	})
	return item, missing("The item", err)
}

// rejudgeAll judges the offers of i that Marc has not answered, without learning from
// them.
func (a *App) rejudgeAll(tx *store.Tx, i store.Item) error {
	offers, err := tx.OffersOf(i.ID)
	if err != nil {
		return err
	}
	for _, o := range offers {
		if o.Source != store.FromSearch {
			continue
		}
		if _, answered, err := tx.Answer(o); err != nil {
			return err
		} else if answered {
			continue
		}
		if _, _, err := rejudge(tx, i, o); err != nil {
			return err
		}
	}
	return nil
}

// DeleteItem removes an item from the list for good.
func (a *App) DeleteItem(ctx context.Context, id int64) error {
	return missing("The item", a.Store.Update(ctx, func(tx *store.Tx) error {
		return errors.Join(tx.DeleteItem(id), tx.DeleteUnusedImages())
	}))
}

// SearchItem looks for an item at the other shops again.
func (a *App) SearchItem(ctx context.Context, id int64) (Item, error) {
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		i, err := tx.ActiveItem(id)
		if err != nil {
			return 0, err
		}
		switch {
		case i.Group != shop.GroupCompare:
			return 0, invalid("Products from this shop are not compared with other shops.")
		case i.NeedsChoice:
			return 0, invalid("Choose a variant first.")
		}
		return id, errors.Join(a.rejudgeAll(tx, i), a.queueSearches(tx, i))
	})
	return item, missing("The item", err)
}

// ChooseVariant picks one of the variants of an item. It can be done again.
func (a *App) ChooseVariant(ctx context.Context, id int64, variantID string) (Item, error) {
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		i, err := tx.ActiveItem(id)
		if err != nil {
			return 0, err
		}
		variants, err := tx.Variants(id)
		if err != nil {
			return 0, err
		}
		var v *store.Variant
		for n := range variants {
			if variants[n].ID == variantID {
				v = &variants[n]
			}
		}
		if v == nil {
			return 0, invalid("This variant is not one of the choices.")
		}
		offers, err := tx.OffersOf(id)
		if err != nil {
			return 0, err
		}
		o := variantOffer(offers)
		if o == nil {
			return 0, &Error{CodeConflict, "The shop's offer was removed. Add the link again."}
		}
		now := a.now()
		changed := o.VariantID != v.ID
		wasOpen := i.NeedsChoice
		o.Variant, o.VariantID, o.EAN, o.MPN = v.Name, v.ID, v.EAN, v.MPN
		if v.URL != "" {
			o.URL = v.URL
		}
		if changed {
			// Nothing about the previous variant holds for this one.
			o.Price, o.PriceAt, o.ManualPrice, o.ManualAt, o.PriceDeclined = nil, time.Time{}, nil, time.Time{}, false
			o.ManualStock = false
		}
		if v.Price != nil {
			// The price is as old as the reading it came from.
			o.Price, o.VATIncluded, o.PriceAt = v.Price, v.VATIncluded, o.CheckedAt
		}
		o.Stock = v.Stock
		if v.ImageID != 0 {
			o.ImageID, i.ImageID = v.ImageID, v.ImageID
		}
		i.NeedsChoice = false
		if changed {
			i.EAN, i.MPN, i.EANOffer, i.MPNOffer = "", v.MPN, 0, 0
			if realBarcode(v.EAN) {
				i.EAN = v.EAN
			}
		}
		pr := a.pricer()
		pr.now = now
		err = errors.Join(tx.UpdateOffer(*o), tx.SetAnswer(*o, true), pr.record(tx, *o), tx.UpdateItem(i))
		if err != nil {
			return 0, err
		}
		if changed && !wasOpen {
			if err := a.rejudgeAll(tx, i); err != nil {
				return 0, err
			}
		}
		if changed {
			return id, a.queueSearches(tx, i)
		}
		return id, nil
	})
	return item, missing("The item", err)
}

// variantOffer returns the offer that the variants of an item belong to: the one its
// link made.
func variantOffer(offers []store.Offer) *store.Offer {
	for n := range offers {
		if offers[n].Source == store.FromLink {
			return &offers[n]
		}
	}
	return nil
}
