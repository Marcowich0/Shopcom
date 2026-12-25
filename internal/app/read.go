package app

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	// readTimeout is for a link Marc is waiting for. It includes the wait for the
	// shop's turn.
	readTimeout = 45 * time.Second
	// refreshTimeout is for a page read in the background.
	refreshTimeout = 2 * time.Minute

	maxLink     = 2000
	maxName     = 300
	maxNotes    = 5000
	maxVariants = 300
)

// parseLink reads a web address that Marc typed, pasted or shared.
func parseLink(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if s != "" && !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || len(s) > maxLink || (u.Scheme != "http" && u.Scheme != "https") ||
		!strings.Contains(u.Hostname(), ".") || u.User != nil || strings.ContainsFunc(s, unicode.IsSpace) {
		return nil, invalid("This is not a web address.")
	}
	u.Host = strings.ToLower(u.Host)
	return u, nil // with its fragment, which can choose a variant
}

// webAddress returns s if it is an http or https address, and otherwise "".
func webAddress(s string) string {
	u, err := url.Parse(s)
	if err != nil || len(s) > maxLink || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return s
}

// line makes one clean line of s, of at most limit characters.
func line(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > limit {
		r = append(r[:limit-1], '…')
	}
	return string(r)
}

// clean limits a product from a page to what the app can keep and show.
func (p pricer) clean(in shop.Product) shop.Product {
	in.Name = line(in.Name, maxName)
	in.Brand = line(in.Brand, 100)
	in.MPN = line(in.MPN, 100)
	in.EAN = digits(in.EAN)
	in.Delivery = line(in.Delivery, 200)
	in.Variant = line(in.Variant, maxName)
	in.Image = webAddress(in.Image)
	in.URL = webAddress(in.URL)
	in.Stock = cleanStock(in.Stock)
	// No shop gives things away; a price of zero means there is none.
	in.Price, in.Listed, in.QuantityPrices = p.cleanPrice(in.Price, in.Listed, in.QuantityPrices, in.VATIncluded)
	if !believable(in.Shipping) || p.tooHigh(*in.Shipping, in.VATIncluded) {
		in.Shipping = nil
	}
	var variants []shop.Variant
	for _, v := range in.Variants[:min(len(in.Variants), maxVariants)] {
		v.Name = line(v.Name, maxName)
		v.MPN = line(v.MPN, 100)
		v.EAN = digits(v.EAN)
		v.Image, v.URL = webAddress(v.Image), webAddress(v.URL)
		v.Stock = cleanStock(v.Stock)
		v.Price, v.Listed, v.QuantityPrices = p.cleanPrice(v.Price, v.Listed, v.QuantityPrices, in.VATIncluded)
		if v.ID != "" && v.Name != "" {
			variants = append(variants, v)
		}
	}
	in.Variants = variants
	return in
}

// cleanPrice drops a price that cannot be one, with what belongs to it, and quantity
// prices that are not discounts.
func (p pricer) cleanPrice(price, listed *shop.Money, quantity []shop.QuantityPrice, vat bool) (*shop.Money, *shop.Money, []shop.QuantityPrice) {
	if !believable(price) || price.Minor == 0 || p.tooHigh(*price, vat) {
		return nil, nil, nil
	}
	if !believable(listed) {
		listed = nil
	}
	var kept []shop.QuantityPrice
	from, lowest := 1, price.Minor
	for _, q := range quantity {
		if q.From > from && q.From <= maxQuantity && q.Price.Currency == price.Currency && q.Price.Minor > 0 && q.Price.Minor < lowest {
			kept = append(kept, q)
			from, lowest = q.From, q.Price.Minor
		}
	}
	return price, listed, kept
}

func cleanStock(s shop.Stock) shop.Stock {
	if s == shop.StockIn || s == shop.StockOut {
		return s
	}
	return shop.StockUnknown
}

// digits returns s without separators if it is a barcode by its form, and else "".
func digits(s string) string {
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	if len(s) < 8 || len(s) > 14 || strings.Trim(s, "0123456789") != "" {
		return ""
	}
	return s
}

// reading is what came out of reading a link.
type reading struct {
	product          shop.Product
	shopID, shopName string
	group            shop.Group
	partial          bool
}

// read reads the product at u. The product is also returned if there is a problem but
// part of it is known, such as a part number that is in the link itself.
func (a *App) read(ctx context.Context, u *url.URL, timeout time.Duration) (reading, *problem) {
	c := a.Internet.Shops.For(u)
	if c == nil {
		p := a.describe("", shop.ErrNotProduct)
		return reading{}, &p
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	found, err := guarded(func() (shop.Product, error) { return c.Read(ctx, u) })
	if to, e := url.Parse(found.URL); c.ID() == generic.ID && e == nil {
		// A short link can lead to a shop that has a better reader.
		if better := a.Internet.Shops.For(to); better != nil && better.ID() != generic.ID {
			c, u = better, to
			found, err = guarded(func() (shop.Product, error) { return c.Read(ctx, u) })
		}
	}
	a.needRates(ctx, found)
	found = a.pricer().clean(found)
	if found.URL == "" {
		found.URL = u.String()
	}
	r := reading{product: found, group: c.Group(), partial: err != nil}
	r.shopID, r.shopName = shopOf(c, found.ShopID, u)
	if err == nil && (found.Name != "" || found.Price != nil) {
		return r, nil
	}
	if err == nil {
		err = shop.ErrNotProduct
	}
	p := a.describe(r.shopID, err)
	if !errors.Is(err, shop.ErrPartial) {
		a.Log.Info("reading a page failed", "shop", r.shopID, "code", p.code, "error", err)
	}
	if found.Name != "" || found.Brand != "" && found.MPN != "" {
		if r.product.Name == "" {
			r.product.Name = found.Brand + " " + found.MPN
		}
		// That a key would help is worth telling.
		if errors.Is(err, shop.ErrPartial) && !errors.Is(err, shop.ErrNeedsKey) && !errors.Is(err, shop.ErrKeyRefused) {
			return r, nil
		}
	}
	return r, &p
}

// usable reports whether there is enough to put on the list.
func (r reading) usable() bool { return r.product.Name != "" }

// shopOf names the shop behind a link. The connector for unknown shops serves many, so
// those are told apart by host.
func shopOf(c shop.Connector, productShop string, u *url.URL) (id, name string) {
	if c != nil && c.ID() != generic.ID {
		return c.ID(), c.Name()
	}
	if id = productShop; id == "" {
		id = generic.ShopID(u)
	}
	name, _ = generic.ShopName(id)
	return id, name
}

// noteShop records whether the last contact with a shop worked.
func noteShop(tx *store.Tx, shopID string, p *problem) error {
	if p == nil {
		return tx.SetShopError(shopID, "", time.Time{})
	}
	if p.code == CodeNotFound || p.code == CodeNotProduct || p.code == CodeNeedsKey && !p.keyRefused || p.code == CodeInvalid {
		return nil // about one page, not the shop
	}
	return tx.SetShopError(shopID, p.message, p.retryAt)
}

// apply writes what the shop shows now into o. It never touches what Marc typed.
func apply(tx *store.Tx, o *store.Offer, p shop.Product, partial bool, now time.Time) error {
	keep := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	keep(&o.Name, p.Name)
	keep(&o.Brand, p.Brand)
	if realBarcode(p.EAN) || !realBarcode(o.EAN) {
		keep(&o.EAN, p.EAN)
	}
	keep(&o.MPN, p.MPN)
	keep(&o.Delivery, p.Delivery)
	if p.Image != "" {
		id, err := tx.ImageFor(p.Image)
		if err != nil {
			return err
		}
		o.ImageID = id
	}
	if p.Price != nil {
		if o.Price == nil || *o.Price != *p.Price || o.VATIncluded != p.VATIncluded {
			o.PriceDeclined = false
		}
		if o.VATIncluded != p.VATIncluded {
			o.Shipping, o.ShippingUncertain = nil, false
		}
		o.Price, o.Listed, o.QuantityPrices, o.PriceAt = p.Price, p.Listed, p.QuantityPrices, now
		o.VATIncluded, o.VATConverted = p.VATIncluded, p.VATConverted
	}
	if p.Shipping != nil && o.VATIncluded == p.VATIncluded || p.Shipping == nil && !partial && p.Price != nil {
		o.Shipping, o.ShippingUncertain = p.Shipping, p.ShippingUncertain
	}
	if !partial {
		o.NoShippingRule = p.NoShippingRule
	}
	if p.Stock != shop.StockUnknown {
		o.Stock, o.ManualStock = p.Stock, false
	} else if !o.ManualStock && !partial {
		o.Stock = p.Stock
	}
	return nil
}

// newOffer is an offer for item i as the shop shows it.
func (a *App) newOffer(tx *store.Tx, itemID int64, r reading, link string, now time.Time) (store.Offer, error) {
	o := store.Offer{
		ItemID: itemID, ShopID: r.shopID, URL: r.product.URL, Link: link, Variant: r.product.Variant,
		State: store.Accepted, Source: store.FromLink, VATIncluded: r.product.VATIncluded,
		Stock: shop.StockUnknown, CreatedAt: now, CheckedAt: now,
	}
	return o, apply(tx, &o, r.product, r.partial, now)
}

// query is what is known about i when looking for it elsewhere. Its variant is a part of
// the name: a part number can stand for every colour.
func query(i store.Item) shop.Query {
	return shop.Query{EAN: i.EAN, Brand: i.Brand, MPN: i.MPN, Name: fullName(i.Name, i.Variant)}
}

func fullName(name, variant string) string {
	if strings.Contains(strings.ToLower(name), strings.ToLower(variant)) {
		return name
	}
	return name + " " + variant
}

// asProduct is o as package match wants it.
func asProduct(o store.Offer) shop.Product {
	return shop.Product{Name: o.Name, Brand: o.Brand, EAN: o.EAN, MPN: o.MPN, Variant: o.Variant}
}

// realBarcode reports whether s identifies a product everywhere, not only at one shop.
func realBarcode(s string) bool {
	_, ok := match.Barcode(s)
	return ok
}

// learn fills in the codes i lacks from an offer that is the same product. It reports
// whether that gives other shops something new to search for.
func learn(i *store.Item, o store.Offer) bool {
	learned := false
	if i.EAN == "" && realBarcode(o.EAN) {
		i.EAN, i.EANOffer, learned = o.EAN, o.ID, true
	}
	if i.MPN == "" && match.SameMPN(o.MPN, o.MPN) && (i.Brand == "" && o.Brand != "" || match.SameBrand(i.Brand, o.Brand)) {
		if i.Brand == "" {
			i.Brand, i.BrandOffer = o.Brand, o.ID
		}
		i.MPN, i.MPNOffer, learned = o.MPN, o.ID, true
	}
	if i.ImageID == 0 {
		i.ImageID = o.ImageID
	}
	return learned
}

// learnedFrom reports whether i has something from an offer.
func learnedFrom(i store.Item, offerID int64) bool {
	return i.BrandOffer == offerID || i.EANOffer == offerID || i.MPNOffer == offerID
}

// unlearn drops everything that i learned from offers. If one of them was another
// product, the others may only have been accepted because of it. What still holds is
// learned again from the offers that remain.
func unlearn(i *store.Item) {
	if i.EANOffer != 0 {
		i.EAN = ""
	}
	if i.MPNOffer != 0 {
		i.MPN = ""
	}
	// A brand is learned with a part number. If Marc typed another number, he saw the
	// brand and left it.
	if i.BrandOffer != 0 && i.MPN == "" {
		i.Brand = ""
	}
	i.BrandOffer, i.EANOffer, i.MPNOffer = 0, 0, 0
}

// otherProduct reports whether the page of o, which has been read before, now shows
// something else than it did: a shop can use a link again, or fall back to another
// variant.
func otherProduct(o store.Offer, p shop.Product) bool {
	if o.PriceAt.IsZero() || len(p.Variants) > 0 {
		return false
	}
	if o.Variant != "" && !sameText(o.Variant, p.Variant) {
		// Some pages have only the name left, which then says which variant it is.
		return p.Variant != "" || !strings.Contains(plain(p.Name), plain(o.Variant)) && !sameCode(o, p)
	}
	if sameText(o.Name, p.Name) && !(realBarcode(o.EAN) && realBarcode(p.EAN)) {
		return false // the shop corrected something else
	}
	was := shop.Query{EAN: o.EAN, Brand: o.Brand, MPN: o.MPN, Name: fullName(o.Name, o.Variant)}
	return match.Compare(was, p).Verdict == match.Different
}

func sameCode(o store.Offer, p shop.Product) bool {
	a, ok := match.Barcode(o.EAN)
	b, _ := match.Barcode(p.EAN)
	return ok && a == b || match.SameMPN(o.MPN, p.MPN)
}

func sameText(a, b string) bool { return plain(a) == plain(b) }

// plain keeps only the letters and digits of s.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// renew writes what the page of o shows now into o. If that is another product, an offer
// that Marc chose himself keeps what it had, and counts as out of stock until he has
// looked. One that Shopcom found is of no use then: gone is true and o is not changed.
func renew(tx *store.Tx, o *store.Offer, p shop.Product, partial bool, now time.Time) (gone bool, err error) {
	if partial || !otherProduct(*o, p) {
		o.CheckedAt, o.Error, o.ErrorCode = now, "", ""
		return false, apply(tx, o, p, partial, now)
	}
	if open, err := openQuestion(tx, *o); err != nil || open {
		return open, err
	}
	o.CheckedAt, o.Stock, o.ManualStock, o.ErrorCode = now, shop.StockOut, false, CodeNotProduct
	o.Error = "The page now shows another product: " + fullName(p.Name, p.Variant) + ". If it is the right one, add its link again."
	return false, nil
}

// fail notes on o why its page could not be read. What was seen before stays.
func fail(o *store.Offer, p *problem) {
	o.Error, o.ErrorCode = p.message, p.code
	if p.code == CodeNotFound {
		o.Stock, o.ManualStock = shop.StockOut, false // a page that is gone sells nothing
	}
}

// openQuestion reports whether Shopcom found o itself and Marc has not said whether it
// is the right product.
func openQuestion(tx *store.Tx, o store.Offer) (bool, error) {
	if o.Source != store.FromSearch {
		return false, nil
	}
	_, answered, err := tx.Answer(o)
	return !answered, err
}
