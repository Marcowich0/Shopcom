// Package currency converts prices to DKK with the daily reference rates of the
// European Central Bank. The feed is free, needs no key, and is updated around 16:00
// CET on working days.
//
//	rates, err := currency.Fetch(ctx, client) // once a day
//	dkk, err := rates.ToDKK(shop.Money{Minor: 1699, Currency: "EUR"})
//
// Rates is plain data that marshals to JSON, so the last good one can be stored and
// used when the feed is down. Day says how old it is; nothing here refuses old rates.
package currency

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// FeedURL is the ECB's daily reference rates.
const FeedURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"

var (
	// ErrUnknown means there is no rate for a currency.
	ErrUnknown = errors.New("no exchange rate for this currency")
	// ErrFeed means the feed did not hold usable rates.
	ErrFeed = errors.New("the exchange rates cannot be read")
)

// Rates holds the reference rates of one day.
type Rates struct {
	// Date is the day the rates are for, as 2006-01-02. It is the previous working
	// day at weekends and in the morning.
	Date string `json:"date"`
	// PerEUR is how much of each currency one euro buys, exactly as published. They
	// stay decimal strings so nothing is lost in a float.
	PerEUR map[string]string `json:"per_eur"`
}

// Fetch gets the current rates.
func Fetch(ctx context.Context, c *fetch.Client) (Rates, error) {
	res, err := c.Get(ctx, FeedURL, fetch.Header("Accept", "application/xml, text/xml"))
	if err != nil {
		return Rates{}, fmt.Errorf("exchange rates: %w", err)
	}
	return Parse(res.Body)
}

// Parse reads the feed.
func Parse(body []byte) (Rates, error) {
	var feed struct {
		Day struct {
			Date  string `xml:"time,attr"`
			Rates []struct {
				Currency string `xml:"currency,attr"`
				Rate     string `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube>Cube"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return Rates{}, fmt.Errorf("%w: %w", ErrFeed, err)
	}
	r := Rates{Date: feed.Day.Date, PerEUR: map[string]string{}}
	for _, c := range feed.Day.Rates {
		r.PerEUR[c.Currency] = c.Rate
	}
	if r.Day().IsZero() {
		return Rates{}, fmt.Errorf("%w: no date", ErrFeed)
	}
	if _, err := r.rate("DKK"); err != nil {
		return Rates{}, fmt.Errorf("%w: no rate for DKK", ErrFeed)
	}
	return r, nil
}

// Day returns Date as a time (midnight UTC), or the zero time if there are no rates.
func (r Rates) Day() time.Time {
	t, err := time.Parse(time.DateOnly, r.Date)
	if err != nil {
		return time.Time{}
	}
	return t
}

// ToDKK converts m, rounding to the nearest øre, halves away from zero. An amount
// already in DKK is returned as it is, also without any rates.
func (r Rates) ToDKK(m shop.Money) (shop.Money, error) {
	if m.Currency == "DKK" {
		return m, nil
	}
	from, err := r.rate(m.Currency)
	if err != nil {
		return shop.Money{}, err
	}
	dkk, err := r.rate("DKK")
	if err != nil {
		return shop.Money{}, err
	}
	// øre = minor / 10^digits(from) / from * dkk * 100
	x := new(big.Rat).SetInt64(m.Minor)
	x.Mul(x, dkk)
	x.Mul(x, big.NewRat(100, pow10(shop.MinorDigits(m.Currency))))
	x.Quo(x, from)
	n, ok := round(x)
	if !ok {
		return shop.Money{}, fmt.Errorf("%d %s is too large to convert", m.Minor, m.Currency)
	}
	return shop.Money{Minor: n, Currency: "DKK"}, nil
}

// decimal bounds what is given to big.Rat, whose own syntax allows huge exponents.
var decimal = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,12})?$`)

func (r Rates) rate(currency string) (*big.Rat, error) {
	if currency == "EUR" {
		return big.NewRat(1, 1), nil
	}
	s := r.PerEUR[currency]
	if decimal.MatchString(s) {
		if x, ok := new(big.Rat).SetString(s); ok && x.Sign() > 0 {
			return x, nil
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrUnknown, currency)
}

func pow10(n int) int64 {
	p := int64(1)
	for range n {
		p *= 10
	}
	return p
}

// round returns x as an integer, halves away from zero, and whether it fits.
func round(x *big.Rat) (int64, bool) {
	// floor(|x| + 1/2) = (2·num + den) / (2·den)
	num := new(big.Int).Abs(x.Num())
	num.Lsh(num, 1).Add(num, x.Denom())
	num.Quo(num, new(big.Int).Lsh(x.Denom(), 1))
	if x.Sign() < 0 {
		num.Neg(num)
	}
	return num.Int64(), num.IsInt64()
}
