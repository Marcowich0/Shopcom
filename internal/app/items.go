package app

import (
	"context"
	"errors"
	"net/url"
	"slices"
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

// NewItem is an item to add. Without a Name, what it is comes from the page at URL.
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
	Buyer            *string
	ProjectID        int64 // 0 for none
}

// Add puts an item on the list. If its link is already on the list, or the link turns
// out to be the same product as an item on the list, created is false and that item is
// returned.
func (a *App) Add(ctx context.Context, n NewItem) (item Item, created bool, err error) {
	i := store.Item{Status: store.Active, Priority: Now, Quantity: 1, Buyer: store.Personal, Group: shop.GroupCompare, CreatedAt: a.now()}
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
	if n.Buyer != nil {
		if i.Buyer, err = buyer(*n.Buyer); err != nil {
			return Item{}, false, err
		}
	}
	if i.Notes, err = notes(n.Notes); err != nil {
		return Item{}, false, err
	}
	i.ProjectID = n.ProjectID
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
		same, err := a.sameItems(tx, r)
		if err != nil {
			return 0, err
		}
		for _, id := range same {
			if _, err := a.attach(tx, id, r, u.String(), failure); err != nil {
				return 0, err
			}
		}
		if len(same) > 0 {
			return same[0], nil
		}
		created = true
		if err := checkProject(tx, i.ProjectID); err != nil {
			return 0, err
		}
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

// sameItems returns the items on the list that are the product in r. There are several
// when Marc has added it again.
func (a *App) sameItems(tx *store.Tx, r reading) (same []int64, err error) {
	offers, err := tx.ActiveOffers()
	if err != nil {
		return nil, err
	}
	for _, o := range offers {
		if o.State != store.Accepted || o.ShopID != r.shopID || o.URL != r.product.URL {
			continue
		}
		if o.Variant == r.product.Variant && (len(r.product.Variants) == 0 || o.VariantID == "") {
			same = append(same, o.ItemID)
		}
	}
	if len(same) > 0 || r.group != shop.GroupCompare || len(r.product.Variants) > 0 {
		return same, nil
	}
	items, err := tx.ActiveItems()
	if err != nil {
		return nil, err
	}
	for _, i := range items {
		if i.Group == shop.GroupCompare && !i.NeedsChoice && match.Compare(query(i), r.product).Verdict == match.Same {
			same = append(same, i.ID)
		}
	}
	return same, nil
}

// create makes a new item out of r.
func (a *App) create(tx *store.Tx, i store.Item, r reading, link string, failure *problem) (int64, error) {
	p := r.product
	i.Name, i.Variant, i.Brand, i.MPN = p.Name, p.Variant, p.Brand, p.MPN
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
	offer, err := a.attach(tx, id, r, link, failure)
	if err != nil {
		return 0, err
	}
	if err := saveVariants(tx, offer, p); err != nil {
		return 0, err
	}
	return id, a.queueSearches(tx, i)
}

// attach adds the product in r, which Marc says is the item, to the item, and returns
// its offer.
func (a *App) attach(tx *store.Tx, itemID int64, r reading, link string, failure *problem) (store.Offer, error) {
	pr := a.pricer()
	o, err := a.newOffer(tx, itemID, r, link, pr.now)
	if err != nil {
		return o, err
	}
	o.MatchReason = reasonYou
	if failure != nil {
		fail(&o, failure)
	}
	offers, err := tx.OffersOf(itemID)
	if err != nil {
		return o, err
	}
	if known := find(offers, o.ShopID, o.URL, o.Variant); known != nil {
		if failure != nil {
			r.product.Name = "" // it may only be the words in the link
		}
		if err := apply(tx, known, r.product, r.partial, pr.now); err != nil {
			return o, err
		}
		known.State, known.Source, known.Link, known.MatchReason = store.Accepted, store.FromLink, link, reasonYou
		known.CheckedAt, known.Error, known.ErrorCode = o.CheckedAt, "", ""
		if failure != nil {
			fail(known, failure)
		}
		err = errors.Join(tx.UpdateOffer(*known), pr.record(tx, *known))
		o = *known
	} else {
		err = pr.insert(tx, &o)
	}
	if err != nil {
		return o, err
	}
	return o, errors.Join(tx.SetAnswer(o, true), a.settle(tx, itemID))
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

// saveVariants stores the choices on the page of o, which was read just now.
func saveVariants(tx *store.Tx, o store.Offer, p shop.Product) error {
	if len(p.Variants) == 0 {
		return nil
	}
	vs := make([]store.Variant, len(p.Variants))
	for n, v := range p.Variants {
		vs[n] = store.Variant{
			ID: v.ID, Name: v.Name, URL: v.URL, OfferID: o.ID, ReadAt: o.CheckedAt, Price: v.Price, Listed: v.Listed, QuantityPrices: v.QuantityPrices,
			VATIncluded: p.VATIncluded, VATConverted: p.VATConverted, Stock: v.Stock, EAN: v.EAN, MPN: v.MPN,
		}
		if v.Image != "" {
			id, err := tx.ImageFor(v.Image)
			if err != nil {
				return err
			}
			vs[n].ImageID = id
		}
	}
	return tx.SetVariants(o.ItemID, vs)
}

func (a *App) addByHand(ctx context.Context, i store.Item, n NewItem) (item Item, created bool, err error) {
	if i.Name, err = name(n.Name); err != nil {
		return Item{}, false, err
	}
	if i.EAN, err = barcode(n.EAN); err != nil {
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
		if err := checkProject(tx, i.ProjectID); err != nil {
			return 0, err
		}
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
	Buyer                                            *string
	ProjectID                                        *int64 // 0 is none
}

// ChangeItem edits an item. New codes make the app search again.
func (a *App) ChangeItem(ctx context.Context, id int64, c ItemChange) (Item, error) {
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		i, err := tx.ActiveItem(id)
		if err != nil {
			return 0, err
		}
		before := i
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
		set(&i.Buyer, c.Buyer, buyer)
		if c.ProjectID != nil && err == nil {
			i.ProjectID, err = *c.ProjectID, checkProject(tx, *c.ProjectID)
		}
		if c.Quantity != nil && err == nil {
			i.Quantity, err = quantity(*c.Quantity)
		}
		if c.ImageURL != nil && err == nil {
			i.ImageID, err = typedImage(tx, *c.ImageURL)
		}
		if err != nil {
			return 0, err
		}
		if i.EAN == before.EAN && i.MPN == before.MPN && i.Brand == before.Brand {
			return id, tx.UpdateItem(i)
		}
		if i.Brand != before.Brand {
			i.BrandOffer = 0
		}
		if i.EAN != before.EAN {
			i.EANOffer = 0
		}
		if i.MPN != before.MPN {
			i.MPNOffer = 0
		}
		// What was learned may have come from the product that the wrong code stood for,
		// and would keep that one on the list.
		unlearn(&i)
		if err := tx.UpdateItem(i); err != nil {
			return 0, err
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
		open, err := openQuestion(tx, o)
		if err == nil && open {
			_, _, err = rejudge(tx, i, o)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// CopyItem adds an item again, for another project or buyer. The copy starts like any new
// item, but with all that is known about the product, so no shop is asked for it.
func (a *App) CopyItem(ctx context.Context, id int64) (Item, error) {
	item, err := a.afterwards(ctx, func(tx *store.Tx) (int64, error) {
		i, err := tx.ActiveItem(id)
		if err != nil {
			return 0, err
		}
		i.Quantity, i.Priority, i.Buyer, i.ProjectID, i.Notes, i.CreatedAt = 1, Now, store.Personal, 0, "", a.now()
		return tx.CopyItem(id, i)
	})
	return item, missing("The item", err)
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
		n := slices.IndexFunc(offers, func(o store.Offer) bool { return o.ID == v.OfferID })
		if n < 0 {
			return 0, &Error{CodeConflict, "The shop's offer was removed. Add the link again."}
		}
		o := offers[n]
		others := slices.Delete(offers, n, n+1)
		changed := o.VariantID != v.ID
		wasOpen := i.NeedsChoice
		o.Variant, o.VariantID, o.EAN, o.MPN = v.Name, v.ID, v.EAN, v.MPN
		if v.URL != "" {
			o.URL = v.URL
		}
		if changed {
			// Nothing about the previous variant holds for this one.
			o.Price, o.Listed, o.QuantityPrices, o.PriceAt, o.ManualStock = nil, nil, nil, time.Time{}, false
			dropManualPrice(&o)
			if !wasOpen {
				o.Shipping, o.ShippingUncertain, o.ManualShipping, o.Delivery = nil, false, nil, ""
			}
			o.Error, o.ErrorCode = "", ""
		}
		if v.Price != nil {
			if v.VATIncluded != o.VATIncluded {
				o.Shipping, o.ShippingUncertain = nil, false
			}
			o.Price, o.Listed, o.QuantityPrices, o.PriceAt = v.Price, v.Listed, v.QuantityPrices, v.ReadAt
			o.VATIncluded, o.VATConverted = v.VATIncluded, v.VATConverted
		}
		if !o.ManualStock {
			o.Stock = v.Stock
		}
		if v.ImageID != 0 {
			o.ImageID, i.ImageID = v.ImageID, v.ImageID
		}
		i.NeedsChoice, i.Variant = false, v.Name
		if changed {
			i.EAN, i.MPN, i.BrandOffer, i.EANOffer, i.MPNOffer = "", v.MPN, 0, 0, 0
			if realBarcode(v.EAN) {
				i.EAN = v.EAN
			}
		}
		if twin := find(others, o.ShopID, o.URL, o.Variant); twin != nil {
			// Marc had added the variant that this offer now is, too.
			if err := tx.DeleteOffer(twin.ID); err != nil {
				return 0, err
			}
			others = slices.DeleteFunc(others, func(o store.Offer) bool { return o.ID == twin.ID })
		}
		if err := errors.Join(tx.UpdateOffer(o), tx.UpdateItem(i)); err != nil {
			return 0, err
		}
		if changed && !wasOpen {
			if err := askAgain(tx, id, others); err != nil {
				return 0, err
			}
		}
		if err := errors.Join(tx.SetAnswer(o, true), a.pricer().record(tx, o)); err != nil || !changed {
			return id, err
		}
		return id, errors.Join(a.rejudgeAll(tx, i), a.queueSearches(tx, i))
	})
	return item, missing("The item", err)
}

// askAgain takes back Marc's answers about the other offers of an item: he gave them for
// the variant he had chosen before.
func askAgain(tx *store.Tx, itemID int64, others []store.Offer) error {
	if err := tx.ForgetAnswers(itemID); err != nil {
		return err
	}
	for _, o := range others {
		if o.Source == store.FromSearch {
			continue // Shopcom judges it again itself
		}
		o.State, o.MatchReason = store.Suggested, "You added it for another variant"
		if err := tx.UpdateOffer(o); err != nil {
			return err
		}
	}
	return nil
}
