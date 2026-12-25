package match

import (
	"regexp"
	"strings"
	"unicode"
)

// placeholders are example codes with a valid check digit that shops leave in.
var placeholders = map[string]bool{
	"1234567890128": true, "123456789012": true, "12345678905": true, "12345670": true,
}

// Barcode returns the comparable form of a barcode, without leading zeros, and
// whether it is a real one. Two real barcodes are the same if their comparable forms
// are equal, so UPC-A 619659173104 is EAN 0619659173104.
//
// A real barcode is a GTIN (GTIN-8, UPC-A, EAN-13 or GTIN-14) with a correct check
// digit that does not start with 2. Because zeros are ignored, it is also accepted
// when a shop has dropped the leading ones.
//
// "Starts with 2" needs care, since the first zero of an EAN-13 only says that the
// rest is a UPC-A. The numbers a shop may make up are EAN-13 2…, EAN-8 2… and UPC-A
// 2…, which is EAN-13 02…. EAN-13 002… is an ordinary UPC-A such as Sony's 027242….
func Barcode(s string) (string, bool) {
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	if len(s) < 8 || len(s) > 14 || strings.Trim(s, "0123456789") != "" {
		return "", false
	}
	code := strings.TrimLeft(s, "0")
	if len(code) < 8 || placeholders[code] || !validCheckDigit(code) {
		return "", false
	}
	// 9 to 11 digits can only be a UPC-A that starts with zeros.
	if code[0] == '2' && (len(code) == 8 || len(code) >= 12) {
		return "", false
	}
	return code, true
}

// validCheckDigit checks the last digit of a GTIN. The weights count from the right,
// so leading zeros make no difference.
func validCheckDigit(code string) bool {
	sum := 0
	for i := range len(code) {
		d := int(code[len(code)-1-i] - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return sum%10 == 0
}

// mpnKey is the form in which two part numbers must be equal. Only case, white space
// and the kind of dash are ignored. Separators count: without them UHP-350-24 and
// UHP-35-024 would be the same.
func mpnKey(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return -1
		case unicode.Is(unicode.Pd, r), r == '\u2212':
			return '-'
		}
		return unicode.ToUpper(r)
	}, s)
}

// compact also drops the separators, to find part numbers that are written almost
// alike. It never leads to an automatic match.
func compact(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, s)
}

// onlySize matches a compact part number that is just a measure, such as "128GB".
var onlySize = regexp.MustCompile(`^[0-9]{1,4}(?:MB|GB|TB|MM|CM|M|INCH|G|KG|ML|CL|L|W|KW|V|A|MA|MAH|AH|WH|PACK|PAK|STK|PCS)$`)

// usableMPN reports whether s can identify a product. Shops also put "N/A", a colour,
// a size or a running number in the field.
func usableMPN(s string) bool {
	c := compact(s)
	return len(c) >= 3 && strings.ContainsAny(c, "0123456789") && strings.Trim(c, "0") != "" && !onlySize.MatchString(c)
}

// SameMPN reports whether two manufacturer part numbers are the same, ignoring only
// case, white space and the kind of dash. Values that are not real part numbers are
// never the same.
func SameMPN(a, b string) bool {
	return usableMPN(a) && usableMPN(b) && mpnKey(a) == mpnKey(b)
}

// companyWords say what kind of company it is, not which. They are only dropped from
// the end of a name.
var companyWords = map[string]bool{
	"inc": true, "incorporated": true, "corp": true, "corporation": true, "co": true, "company": true,
	"ltd": true, "limited": true, "llc": true, "gmbh": true, "ag": true, "kg": true, "se": true, "sa": true,
	"bv": true, "nv": true, "ab": true, "as": true, "aps": true, "oy": true, "plc": true, "international": true,
	"enterprise": true, "enterprises": true, "technology": true, "technologies": true, "electronics": true,
}

// brandAliases maps other names of a brand to one. It holds only names of the same
// company that cannot mean another brand. Hewlett Packard Enterprise, for example, is
// not HP.
var brandAliases = map[string]string{
	"wd":                       "westerndigital",
	"wdc":                      "westerndigital",
	"wdwesterndigital":         "westerndigital",
	"westerndigitalwd":         "westerndigital",
	"hewlettpackard":           "hp",
	"hewlettpackardenterprise": "hpe",
	"hpenterprise":             "hpe",
	"ubiquitinetworks":         "ubiquiti",
	"ubnt":                     "ubiquiti",
	"crucialbymicron":          "crucial",
	"bambu":                    "bambulab",
	"asustek":                  "asus",
	"asustekcomputer":          "asus",
	"stm":                      "stmicroelectronics",
	"nxpsemiconductors":        "nxp",
	"ti":                       "texasinstruments",
}

// brandKey is the form in which two brands must be equal.
func brandKey(s string) string {
	// "A/S" and "B.V." are one word.
	s = strings.NewReplacer(".", "", "/", "", "'", "", "®", "", "™", "").Replace(strings.ToLower(s))
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if a, ok := brandAliases[strings.Join(words, "")]; ok {
		return a
	}
	for len(words) > 1 && companyWords[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	key := strings.Join(words, "")
	if a, ok := brandAliases[key]; ok {
		return a
	}
	return key
}

// SameBrand reports whether two brand names mean the same brand, such as "Mean Well"
// and "MEANWELL ENTERPRISES", or "WD" and "Western Digital". An empty name is never
// the same as anything.
func SameBrand(a, b string) bool {
	k := brandKey(a)
	return k != "" && k == brandKey(b)
}
