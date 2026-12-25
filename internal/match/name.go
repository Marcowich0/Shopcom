package match

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// A name is broken into words and traits. A trait is something the exact same product
// must agree on, such as "storage: 128 GB", "colour: black" or, for model names that
// follow one pattern, "wh-#xm#: wh-1000xm4".
type name struct {
	words  map[string]bool
	traits map[string][]trait
}

type trait struct {
	text string
	size *big.Rat // nil if it is not a measure
}

// units gives each unit a kind and how many base units it is.
var units = map[string]struct {
	kind string
	size *big.Rat
}{
	"mb": {"small storage", big.NewRat(1, 1)}, "gb": {"storage", big.NewRat(1, 1)}, "tb": {"storage", big.NewRat(1000, 1)},
	"mm": {"length", big.NewRat(1, 1)}, "cm": {"length", big.NewRat(10, 1)}, "m": {"length", big.NewRat(1000, 1)}, "meter": {"length", big.NewRat(1000, 1)},
	"in": {"screen size", big.NewRat(1, 1)}, "inch": {"screen size", big.NewRat(1, 1)}, "tommer": {"screen size", big.NewRat(1, 1)}, `"`: {"screen size", big.NewRat(1, 1)}, "”": {"screen size", big.NewRat(1, 1)},
	"g": {"weight", big.NewRat(1, 1)}, "kg": {"weight", big.NewRat(1000, 1)},
	"ml": {"volume", big.NewRat(1, 1)}, "cl": {"volume", big.NewRat(10, 1)}, "l": {"volume", big.NewRat(1000, 1)}, "liter": {"volume", big.NewRat(1000, 1)},
	"w": {"power", big.NewRat(1, 1)}, "watt": {"power", big.NewRat(1, 1)}, "kw": {"power", big.NewRat(1000, 1)},
	"v": {"voltage", big.NewRat(1, 1)}, "volt": {"voltage", big.NewRat(1, 1)},
	"a": {"current", big.NewRat(1, 1)}, "ma": {"current", big.NewRat(1, 1000)},
	"mah": {"battery capacity", big.NewRat(1, 1)}, "ah": {"battery capacity", big.NewRat(1000, 1)}, "wh": {"battery energy", big.NewRat(1, 1)},
	"pack": {"pack size", big.NewRat(1, 1)}, "pak": {"pack size", big.NewRat(1, 1)}, "stk": {"pack size", big.NewRat(1, 1)}, "pcs": {"pack size", big.NewRat(1, 1)},
}

var colours = map[string]string{
	"black": "black", "sort": "black", "white": "white", "hvid": "white", "blue": "blue", "blå": "blue",
	"red": "red", "rød": "red", "green": "green", "grøn": "green", "yellow": "yellow", "gul": "yellow",
	"grey": "grey", "gray": "grey", "grå": "grey", "silver": "silver", "sølv": "silver", "gold": "gold", "guld": "gold",
	"purple": "purple", "violet": "purple", "lilla": "purple", "orange": "orange", "pink": "pink", "lyserød": "pink",
	"brown": "brown", "brun": "brown", "beige": "beige", "transparent": "transparent", "gennemsigtig": "transparent",
}

// editions are words that make it another product when only one name has them.
var editions = map[string]bool{
	"pro": true, "plus": true, "max": true, "ultra": true, "lite": true, "mini": true, "xl": true, "ti": true, "super": true,
}

// addOns are words that tell an accessory from the thing it is for.
var addOns = map[string]bool{
	"til": true, "for": true, "kompatibel": true, "compatible": true, "cover": true, "case": true, "etui": true,
	"refurbished": true, "brugt": true, "renoveret": true,
}

// filler words say nothing about which product it is.
var filler = map[string]bool{
	"og": true, "and": true, "med": true, "with": true, "the": true, "in": true, "of": true, "af": true, "op": true, "to": true, "up": true,
	"inkl": true, "incl": true, "dk": true, "en": true, "et": true,
}

var (
	// Speeds vary between shops (read or write), efficiency marks look like colours,
	// and "3-in-1" is not a size.
	noise = regexp.MustCompile(`(?:\bmax\.? )?\d+(?:[.,]\d+)?\s*[kmgt]b(?:it)?(?:/s|ps)|80\s*(?:\+|plus)\s*(?:bronze|silver|gold|platinum|titanium|guld|sølv)?|\d+\s*-?in-?\s*\d+\b`)
	// A number with a unit, not inside a longer code. A measure like 10x20 is left out.
	measure = regexp.MustCompile(`(^|[\s(/,;+-])(\d{1,6}(?:[.,]\d{1,3})?)[\s-]?(mb|gb|tb|mm|cm|meter|m|inch|in|tommer|"|”|kg|g|ml|cl|liter|l|kw|watt|w|volt|v|ma|mah|ah|wh|a|pack|pak|stk|pcs)($|[\s)/,;.+-])`)
	token   = regexp.MustCompile(`[\p{L}\p{N}]+(?:[-_.][\p{L}\p{N}]+)*`)
	digits  = regexp.MustCompile(`\d+`)
	number  = regexp.MustCompile(`^\d{1,4}(?:\.\d{1,2})?$`)
	letters = regexp.MustCompile(`\p{L}`)
)

// maxName is far longer than any real name, and keeps a hostile page from costing
// time.
const maxName = 500

func parseName(s string) name {
	n := name{words: map[string]bool{}, traits: map[string][]trait{}}
	if len(s) > maxName {
		s = strings.ToValidUTF8(s[:maxName], "")
	}
	s = strings.ToLower(s)
	s = noise.ReplaceAllString(s, " ")
	// Measures may share the separator between them, so take one at a time.
	for {
		m := measure.FindStringSubmatchIndex(s)
		if m == nil {
			break
		}
		value, unit := s[m[4]:m[5]], units[s[m[6]:m[7]]]
		size, ok := new(big.Rat).SetString(strings.Replace(value, ",", ".", 1))
		if ok {
			text := strings.Replace(value, ",", ".", 1) + " " + unitText(s[m[6]:m[7]])
			n.add(unit.kind, trait{text: text, size: size.Mul(size, unit.size)})
			n.words[unit.kind+size.RatString()] = true
		}
		s = s[:m[4]] + " ; " + s[m[7]:]
	}
	previous := ""
	for _, w := range token.FindAllString(s, -1) {
		c, isColour := colours[w]
		switch {
		case isColour:
			n.add("colour", trait{text: c})
			n.words[c] = true
		case filler[w]:
		default:
			n.words[w] = true
		}
		switch {
		case number.MatchString(w):
			// "iphone 15": the number belongs to the word before it.
			if letters.MatchString(previous) {
				n.add(previous+" #", trait{text: previous + " " + w})
			}
		case digits.MatchString(w) && letters.MatchString(w):
			n.add(digits.ReplaceAllString(w, "#"), trait{text: strings.ToUpper(w)})
		}
		previous = w
	}
	return n
}

// unitText undoes the lower case for units that are not written that way.
func unitText(unit string) string {
	switch unit {
	case "mb", "gb", "tb", "w", "v", "a":
		return strings.ToUpper(unit)
	case "ma", "mah", "ah", "wh", "kw":
		return strings.NewReplacer("a", "A", "w", "W").Replace(unit)
	}
	if unit == `"` || unit == "”" {
		return "inch"
	}
	return unit
}

func (n name) add(kind string, t trait) {
	for _, old := range n.traits[kind] {
		if old.same(t) {
			return
		}
	}
	n.traits[kind] = append(n.traits[kind], t)
}

// same compares traits. Measures may be 3 % apart, since 350 W is also sold as
// 350.4 W and 1 TB as 1024 GB.
func (t trait) same(o trait) bool {
	if t.size == nil || o.size == nil {
		return t.text == o.text
	}
	diff := new(big.Rat).Sub(t.size, o.size)
	limit := new(big.Rat).Mul(big.NewRat(3, 100), o.size)
	if t.size.Cmp(o.size) > 0 {
		limit.Mul(big.NewRat(3, 100), t.size)
	}
	return diff.Abs(diff).Cmp(limit) <= 0
}

// conflict describes a trait on which the names contradict each other, or is "". It
// takes something on both sides that the other lacks: a name that only says more than
// the other is no contradiction.
func conflict(a, b name) string {
	kinds := make([]string, 0, len(a.traits))
	for k := range a.traits {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	for _, k := range kinds {
		onlyA, onlyB := missing(a.traits[k], b.traits[k]), missing(b.traits[k], a.traits[k])
		if onlyA == "" || onlyB == "" {
			continue
		}
		what := k
		if strings.Contains(k, "#") {
			what = "model"
		}
		return fmt.Sprintf("different %s: %s and %s", what, onlyA, onlyB)
	}
	return ""
}

// missing returns the first of from that is not in the others.
func missing(from, others []trait) string {
	for _, t := range from {
		if !slices.ContainsFunc(others, t.same) {
			return t.text
		}
	}
	return ""
}

// similarity says how alike two names are, from 0 to 100. Words with digits count
// double. It is mostly the share of the shorter name found in the longer one, since
// some shops put the whole specification in the name.
func similarity(a, b name) int {
	weight := func(w string) int {
		if strings.IndexFunc(w, unicode.IsDigit) >= 0 {
			return 2
		}
		return 1
	}
	sum := func(n name) (s int) {
		for w := range n.words {
			s += weight(w)
		}
		return s
	}
	shared := 0
	for w := range a.words {
		if b.words[w] {
			shared += weight(w)
		}
	}
	sa, sb := sum(a), sum(b)
	if shared == 0 {
		return 0
	}
	score := 70*shared/min(sa, sb) + 30*shared/(sa+sb-shared)
	for _, special := range []map[string]bool{editions, addOns} {
		for w := range special {
			if a.words[w] != b.words[w] {
				return score * 7 / 10
			}
		}
	}
	return score
}
