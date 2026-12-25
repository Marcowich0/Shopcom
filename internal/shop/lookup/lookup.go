// Package lookup is the way every shop with a result list is searched: by barcode,
// then by part number, then by name, reading few product pages and none that the
// result list already rules out.
//
//	return lookup.Find(ctx, q, lookup.Queries(q), lookup.Shop{List: c.list, Read: c.read})
package lookup

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const (
	// maxReads is how many product pages one search may open.
	maxReads = 4
	// maxTrusted is how many results a barcode may have and still be believed. A shop
	// that shows more has given up on the barcode and shows something else.
	maxTrusted = 3
	// maxWords is how much of a name is searched for. Shops answer longer queries with
	// anything that has one of the words.
	maxWords = 5
	// shortMPN is the length under which a part number needs the brand beside it. For
	// longer ones the brand only adds noise, and shops spell it differently.
	shortMPN = 6
)

// Kind is what a query is made of.
type Kind int

const (
	ByBarcode Kind = iota
	ByMPN
	ByName
)

// Query is one text to search for.
type Query struct {
	Kind Kind
	Text string
}

// Candidate is a product as a result list shows it. MPN may be empty.
type Candidate struct {
	// ID is the shop's own number for the product, so that no page is read twice.
	ID   string
	URL  string
	Name string
	MPN  string
}

// Shop is what a connector must be able to do.
type Shop struct {
	// List returns the results for a text, best first. No results is no error, and
	// shop.ErrNotFound means the same.
	List func(ctx context.Context, text string) ([]Candidate, error)
	// Read returns the product on a candidate's page.
	Read func(ctx context.Context, c Candidate) (shop.Product, error)
	// Checked means that List has already left out what is not worth reading.
	Checked bool
}

// Find runs the queries in order and reads the pages of the most likely results. If
// one is certain to be the product, it is returned alone and the search ends there. If
// that one is sold out and the shop lists the product more than once, it is the first in
// stock.
// Otherwise the ones that may be it are returned, and the name is only searched for if
// there are none yet.
//
// If the shop fails halfway, what was found so far is returned with the error.
func Find(ctx context.Context, q shop.Query, queries []Query, s Shop) ([]shop.Product, error) {
	var found []shop.Product
	seen := map[string]bool{}
	for _, query := range queries {
		if query.Kind == ByName && len(found) > 0 {
			break
		}
		results, err := s.List(ctx, query.Text)
		if err != nil && !errors.Is(err, shop.ErrNotFound) {
			return found, err
		}
		if !s.Checked {
			results = likely(q, query.Kind, results)
		}
		var soldOut *shop.Product // certain to be the product
		for _, c := range results {
			if seen[c.ID] || soldOut != nil && !again(*soldOut, query.Kind, c) {
				continue
			}
			if len(seen) == maxReads {
				if soldOut != nil {
					break
				}
				return found, nil
			}
			seen[c.ID] = true
			p, err := s.Read(ctx, c)
			switch {
			case errors.Is(err, shop.ErrNotFound), errors.Is(err, shop.ErrNotProduct):
				continue
			case err != nil && !errors.Is(err, shop.ErrPartial):
				if soldOut != nil {
					return []shop.Product{*soldOut}, err
				}
				return found, err
			}
			switch match.Compare(q, p).Verdict {
			case match.Same:
				if p.Stock != shop.StockOut {
					return []shop.Product{p}, nil
				}
				if soldOut == nil {
					soldOut = &p
				}
			case match.Suggest:
				found = append(found, p)
			}
		}
		if soldOut != nil {
			return []shop.Product{*soldOut}, nil
		}
	}
	return found, nil
}

// again reports whether c may be the product p once more: it has the same part number, or
// none to tell and was found by the barcode.
func again(p shop.Product, kind Kind, c Candidate) bool {
	return match.SameMPN(p.MPN, c.MPN) || kind == ByBarcode && c.MPN == ""
}

// likely returns the results worth reading, with those that have the right part number
// first.
func likely(q shop.Query, kind Kind, results []Candidate) []Candidate {
	var first, rest []Candidate
	for _, c := range results {
		switch {
		case match.SameMPN(q.MPN, c.MPN):
			first = append(first, c)
		case kind == ByBarcode && len(results) <= maxTrusted,
			match.Compare(q, shop.Product{Name: c.Name, MPN: c.MPN}).Verdict != match.Different:
			rest = append(rest, c)
		}
	}
	return append(first, rest...)
}

// Queries returns what to search for, best first. A code that cannot identify a
// product is left out.
func Queries(q shop.Query) []Query {
	var out []Query
	if code, ok := match.Barcode(q.EAN); ok {
		// Shops store EAN-13, with the zero that a UPC-A lacks.
		for len(code) > 8 && len(code) < 13 {
			code = "0" + code
		}
		out = append(out, Query{ByBarcode, code})
	}
	if match.SameMPN(q.MPN, q.MPN) {
		text := strings.TrimSpace(q.MPN)
		if len(text) < shortMPN {
			text = strings.TrimSpace(q.Brand + " " + text)
		}
		out = append(out, Query{ByMPN, text})
	}
	if name := NameQuery(q); name != "" {
		out = append(out, Query{ByName, name})
	}
	return out
}

var (
	speed = regexp.MustCompile(`(?i)\b(?:max\.? )?\d+(?:[.,]\d+)?\s*[kmgt]b(?:it)?(?:/s|ps)`)
	aside = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)
	size  = regexp.MustCompile(`(?i)^\d+(?:[.,]\d+)?(?:[gmt]b|[cm]?m|m?ah|k?g|k?w|v|a|cl|ml|l|")$`)
	// split finds a size written with a space, "128 GB".
	split = regexp.MustCompile(`(?i)(\d) (gb|tb|mb|mm|cm|m|mah|ah|kg|g|kw|w|v|a|cl|ml|l)\b`)
)

// NameQuery returns the few words of a name to search for: the brand, the first words
// and the first size, without the part number, which is searched for on its own, and
// without "used", since shops have the product new.
func NameQuery(q shop.Query) string {
	name := aside.ReplaceAllString(speed.ReplaceAllString(q.Name, " "), " ")
	name = split.ReplaceAllString(name, "$1$2")
	var words []string
	hasSize := false
	add := func(w string) {
		isSize := size.MatchString(w)
		if len(words) < maxWords-1 || isSize && !hasSize && len(words) < maxWords {
			words = append(words, w)
			hasSize = hasSize || isSize
		}
	}
	if q.Brand != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(q.Brand)) {
		add(q.Brand)
	}
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune(" ,;/|\u00a0", r) }) {
		w = strings.Trim(w, "-–:.&+*'")
		if len(w) == 0 || len(w) == 1 && (w < "0" || w > "9") || match.SameMPN(w, q.MPN) || match.Used(w) {
			continue
		}
		add(w)
	}
	text := strings.Join(words, " ")
	if strings.EqualFold(text, strings.TrimSpace(q.Brand)) {
		return "" // the brand alone finds everything it makes
	}
	return text
}
