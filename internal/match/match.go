// Package match decides whether a product found at a shop is the exact same product
// as one Marc has on the list. It does no I/O.
//
//	r := match.Compare(query, candidate)
//	switch r.Verdict {
//	case match.Same:      // accept automatically
//	case match.Suggest:   // show to Marc, with r.Reason
//	case match.Different: // drop
//	}
//
// The rules, in order:
//
//  1. Same real barcode: Same. See Barcode for what is real.
//  2. Same brand and same MPN: Same, also if the barcodes differ. A manufacturer's
//     part number is one product, while the same part often has several barcodes, for
//     regions and packaging. There is one exception: if the names contradict each
//     other, such as 64 GB and 128 GB or black and silver, a shop has put a series in
//     the MPN field, and it becomes a suggestion.
//  3. Clearly another product: Different, so that search noise is not shown. That is
//     when the part numbers or the brands differ, the names contradict each other on
//     size, colour or model, or the names have too little in common.
//  4. Anything else: Suggest.
//
// If one of the two is used or refurbished, it is never Same, only Suggest.
//
// Same is only ever given by rules 1 and 2. Everything about names only decides
// between Suggest and Different.
package match

import (
	"strings"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// Verdict is the outcome of a comparison.
type Verdict string

const (
	Same      Verdict = "same"
	Suggest   Verdict = "suggest"
	Different Verdict = "different"
)

// Result is a verdict and why, in words for Marc.
type Result struct {
	Verdict Verdict
	Reason  string
}

const (
	// enough is the similarity (0-100) that names need for a suggestion.
	enough = 50
	// high is what they need if something else speaks against it.
	high = 75
)

// Compare compares the product wanted with one found at a shop.
func Compare(want shop.Query, got shop.Product) Result {
	r := compare(want, got)
	if r.Verdict == Same && (Used(want.Name) || Used(got.Name+" "+got.Variant)) {
		return Result{Suggest, r.Reason + ", but one of them is used or refurbished"}
	}
	return r
}

func compare(want shop.Query, got shop.Product) Result {
	wantCode, wantReal := Barcode(want.EAN)
	gotCode, gotReal := Barcode(got.EAN)
	if wantReal && gotReal && wantCode == gotCode {
		return Result{Same, "Same barcode"}
	}
	otherCode := wantReal && gotReal

	a, b := parseName(want.Name), parseName(got.Name+" "+got.Variant)
	contradiction := conflict(a, b)
	alike := similarity(a, b)

	sameBrand := SameBrand(want.Brand, got.Brand)
	if SameMPN(want.MPN, got.MPN) {
		switch {
		case sameBrand && contradiction != "":
			return Result{Suggest, "Same brand and part number, but " + contradiction}
		case sameBrand:
			return Result{Same, "Same brand and part number"}
		case want.Brand == "" || got.Brand == "":
			return Result{Suggest, "Same part number, but not both shops name the brand"}
		case len(compact(want.MPN)) >= 6 && contradiction == "":
			return Result{Suggest, "Same part number, but the brands are " + want.Brand + " and " + got.Brand}
		}
		return Result{Different, "Different brands: " + want.Brand + " and " + got.Brand}
	}

	if want.Brand != "" && got.Brand != "" && !sameBrand && !mentions(got.Name, want.Brand) && !mentions(want.Name, got.Brand) {
		return Result{Different, "Different brands: " + want.Brand + " and " + got.Brand}
	}

	// The part number says more than details that shops write in their own way. If the
	// names contradict each other, though, one with "til" or "case" is an accessory.
	const inName = "The part number is in the name"
	named := (mentionsMPN(got.Name, want.MPN) || mentionsMPN(want.Name, got.MPN)) &&
		(contradiction == "" || !differ(addOns, a, b))

	if usableMPN(want.MPN) && usableMPN(got.MPN) {
		switch compareMPN(want.MPN, got.MPN) {
		case written:
			return Result{Suggest, "The part numbers are only written differently: " + want.MPN + " and " + got.MPN}
		case longer:
			if !otherCode && contradiction == "" {
				return Result{Suggest, "One part number is a longer form of the other: " + want.MPN + " and " + got.MPN}
			}
			return Result{Different, "Different part numbers: " + want.MPN + " and " + got.MPN}
		case sibling:
			return Result{Different, "Different part numbers: " + want.MPN + " and " + got.MPN}
		}
		// The numbers have nothing in common, so one may be a shop's own.
		if otherCode {
			return Result{Different, "Different barcodes and part numbers"}
		}
		if named {
			return Result{Suggest, inName}
		}
		if contradiction != "" {
			return Result{Different, capital(contradiction)}
		}
		if alike < high {
			return Result{Different, "Different part numbers: " + want.MPN + " and " + got.MPN}
		}
		return Result{Suggest, "Very similar name, but another part number"}
	}

	// One side has no part number. It may still be in the name.
	if named {
		return Result{Suggest, inName}
	}
	if contradiction != "" {
		return Result{Different, capital(contradiction)}
	}
	switch {
	case otherCode && alike < high:
		return Result{Different, "Different barcodes"}
	case otherCode:
		return Result{Suggest, "Very similar name, but another barcode"}
	case alike < enough:
		return Result{Different, "The names have too little in common"}
	}
	return Result{Suggest, "Similar name"}
}

type relation int

const (
	unrelated relation = iota
	written            // the same apart from separators
	longer             // one is the other plus a suffix after a separator
	sibling            // two numbers in the same series
)

func compareMPN(a, b string) relation {
	a, b = mpnKey(a), mpnKey(b)
	if len(a) > len(b) {
		a, b = b, a
	}
	ca, cb := compact(a), compact(b)
	switch {
	case ca == cb:
		return written
	case strings.HasPrefix(b, a) && strings.ContainsRune("-/#. ", rune(b[len(a)])):
		return longer
	}
	prefix := 0
	for prefix < min(len(ca), len(cb)) && ca[prefix] == cb[prefix] {
		prefix++
	}
	if prefix >= 3 && prefix*2 >= min(len(ca), len(cb)) {
		return sibling
	}
	return unrelated
}

// mentions reports whether a name has brand in it as whole words.
func mentions(name, brand string) bool {
	words := func(s string) string {
		return " " + strings.Join(token.FindAllString(strings.ToLower(s), -1), " ") + " "
	}
	b := words(brand)
	return strings.TrimSpace(b) != "" && strings.Contains(words(name), b)
}

// mentionsMPN reports whether a name has the part number in it as a whole word. Short
// ones are too likely to mean something else.
func mentionsMPN(name, mpn string) bool {
	key := mpnKey(mpn)
	if !usableMPN(mpn) || len(compact(mpn)) < 5 {
		return false
	}
	// A slash can separate two things, or be a part of the number.
	for _, separators := range []string{" ,;()[]|\u00a0", " ,;()[]|\u00a0/:"} {
		for _, w := range strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune(separators, r) }) {
			if mpnKey(w) == key {
				return true
			}
		}
	}
	return false
}

func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
