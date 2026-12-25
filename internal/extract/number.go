package extract

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// ErrNoPrice means a text does not hold exactly one price.
var ErrNoPrice = errors.New("no price in the text")

var (
	machineNumber = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]+)?$`)
	// A number with spaces or apostrophes between the thousands, or any other.
	humanNumber = regexp.MustCompile(`[0-9]{1,3}(?:[ '’][0-9]{3})+(?:[.,][0-9]+)?|[0-9][0-9.,]*`)
	currencyISO = regexp.MustCompile(`\b[A-Z]{3}\b`)
)

// ParseDecimal reads an amount in the form machines use, with a dot before the
// decimals: "351", "351.00". "1.234" is therefore 1.23, not 1234.
func ParseDecimal(s, currency string) (shop.Money, error) {
	s = strings.TrimSpace(s)
	if !machineNumber.MatchString(s) {
		return shop.Money{}, fmt.Errorf("%w: %q", ErrNoPrice, s)
	}
	whole, decimals, _ := strings.Cut(s, ".")
	return amount(whole, decimals, currency)
}

// ParsePrice reads a price written for people, in Danish or English style:
// "1.234,50 kr.", "1.234", "351,-", "1,234.50", "€ 16.99", "DKK 1 234,50".
// The text names the currency; if it does not, or only says "kr", currency is used,
// and DKK if that is empty. It is an error if the text holds more than one number,
// since it would be a guess which one is the price.
//
// One dot or comma followed by exactly three digits separates thousands. That is
// right for both styles, since prices do not have three decimals.
func ParsePrice(text, currency string) (shop.Money, error) {
	fail := func() (shop.Money, error) {
		return shop.Money{}, fmt.Errorf("%w: %q", ErrNoPrice, truncate(text, 80))
	}
	s := squeeze(text)
	at := humanNumber.FindAllStringIndex(s, -1)
	if len(at) != 1 {
		return fail()
	}
	if before := strings.TrimRight(s[:at[0][0]], " "); strings.HasSuffix(before, "-") || strings.HasSuffix(before, "−") {
		return fail() // negative, or part of a code
	}
	if c := currencyIn(s); c != "" {
		currency = c
	} else if currency == "" {
		currency = "DKK"
	}
	number := strings.TrimRight(s[at[0][0]:at[0][1]], ".,")
	whole, decimals, ok := splitNumber(number)
	if !ok {
		return fail()
	}
	m, err := amount(whole, decimals, currency)
	if err != nil {
		return fail()
	}
	return m, nil
}

// splitNumber finds the decimals of a number and removes the thousands separators.
func splitNumber(s string) (whole, decimals string, ok bool) {
	s = strings.NewReplacer("'", " ", "’", " ").Replace(s)
	sep := ""
	switch last := strings.LastIndexAny(s, ".,"); {
	case last < 0:
	case strings.Count(s, s[last:last+1]) > 1:
		// "1.234.567" has no decimals.
	case strings.ContainsAny(s[:last], "., ") || len(s)-last-1 != 3 || last > 3 || s[0] == '0':
		sep = s[last : last+1]
	}
	whole = s
	if sep != "" {
		i := strings.LastIndex(s, sep)
		whole, decimals = s[:i], s[i+1:]
	}
	groups := strings.FieldsFunc(whole, func(r rune) bool { return r == '.' || r == ',' || r == ' ' })
	if len(groups) == 0 || strings.Contains(whole, ".") && strings.Contains(whole, ",") {
		return "", "", false
	}
	for i, g := range groups {
		if len(groups) > 1 && (i == 0 && len(g) > 3 || i > 0 && len(g) != 3) {
			return "", "", false
		}
	}
	return strings.Join(groups, ""), decimals, true
}

// amount builds Money, rounding surplus decimals to the nearest minor unit.
func amount(whole, decimals, currency string) (shop.Money, error) {
	digits := shop.MinorDigits(currency)
	up := len(decimals) > digits && decimals[digits] >= '5'
	for len(decimals) < digits {
		decimals += "0"
	}
	n, err := strconv.ParseInt(whole+decimals[:digits], 10, 64)
	if err != nil {
		return shop.Money{}, fmt.Errorf("%w: %w", ErrNoPrice, err)
	}
	if up {
		n++
	}
	return shop.Money{Minor: n, Currency: currency}, nil
}

// currencyIn returns the currency a text names, or "". "kr" is not enough to tell
// Danish, Swedish and Norwegian kroner apart, so it does not count.
func currencyIn(s string) string {
	for _, c := range currencyISO.FindAllString(s, -1) {
		if known[c] {
			return c
		}
	}
	for _, sym := range []struct{ sign, code string }{{"€", "EUR"}, {"£", "GBP"}, {"$", "USD"}} {
		if strings.Contains(s, sym.sign) {
			return sym.code
		}
	}
	return ""
}

var known = map[string]bool{
	"DKK": true, "EUR": true, "SEK": true, "NOK": true, "USD": true, "GBP": true, "CHF": true,
	"PLN": true, "CZK": true, "HUF": true, "CNY": true, "JPY": true, "ISK": true, "RON": true,
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

var (
	outOfStock = regexp.MustCompile(`udsolgt|ikke tilgængelig|udgået|restordre|out of stock|sold out|unavailable` +
		// "ikke længere på lager", "no longer in stock"
		`|\b(?:ikke|ej)(?: \p{L}+){0,3} lager|\b(?:not|no longer|never)(?: \p{L}+){0,3} in stock` +
		// "0 stk. på lager", "Antal på lager: 0"
		`|\b0 (?:stk\.? )?(?:på lager|in stock)|(?:på lager|in stock): ?0(?:[^0-9.,–-]|$)` +
		// "forventes på lager", "giv besked, når varen er på lager", "back in stock soon"
		`|\b(?:forventes|forventet|ventes|kommer|snart|når|soon|expected|when)(?: \p{L}+){0,3} (?:på lager|in stock)` +
		`|(?:på lager|in stock)(?: igen| again)? (?:snart|soon|(?:om|fra|den|d\.|i uge|uge|in|from|on)(?: den| d\.)? ?[0-9])`)
	inStock = regexp.MustCompile(`på lager|in stock|lagervare`)
)

// ParseStock reads a schema.org availability ("https://schema.org/InStock"), a feed
// value ("in stock") or a Danish or English text. Anything that cannot be sent home
// now, such as a pre-order or a product only sold in the store, counts as out of
// stock.
func ParseStock(s string) shop.Stock {
	key := strings.ToLower(lastSegment(s))
	switch strings.NewReplacer(" ", "", "_", "", "-", "").Replace(key) {
	case "instock", "limitedavailability", "onlineonly":
		return shop.StockIn
	case "outofstock", "soldout", "discontinued", "backorder", "preorder", "presale", "instoreonly", "reserved", "oos":
		return shop.StockOut
	}
	text := strings.ToLower(squeeze(s))
	switch {
	case outOfStock.MatchString(text):
		return shop.StockOut
	case inStock.MatchString(text):
		return shop.StockIn
	}
	return shop.StockUnknown
}
