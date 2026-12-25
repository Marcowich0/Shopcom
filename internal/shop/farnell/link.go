package farnell

import (
	"net/url"
	"regexp"
	"strings"
)

// link is what a Farnell product link says.
type link struct {
	Brand, MPN string
	Code       string // Farnell's order code
	Path       string // without a language
}

var (
	orderCode = regexp.MustCompile(`^[0-9]{5,9}[A-Za-z]{0,3}$`)
	language  = regexp.MustCompile(`^[a-z]{2}-[A-Z]{2}$`)
)

// parseLink reads "/mean-well/uhp-350-24/power-supply-ac-dc-24v-14-6a/dp/3002717".
// The short form "/dp/3002717" has no brand and MPN.
func parseLink(u *url.URL) (link, bool) {
	host := strings.ToLower(u.Hostname())
	if host != "farnell.com" && !strings.HasSuffix(host, ".farnell.com") {
		return link{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if language.MatchString(parts[0]) {
		parts = parts[1:]
	}
	n := len(parts)
	if n < 2 || !strings.EqualFold(parts[n-2], "dp") || !orderCode.MatchString(parts[n-1]) {
		return link{}, false
	}
	l := link{Code: strings.ToUpper(parts[n-1]), Path: "/" + strings.Join(parts, "/")}
	if n >= 4 && parts[0] != "" && parts[1] != "" {
		l.Brand, l.MPN = brandName(parts[0]), strings.ToUpper(parts[1])
	}
	return l, true
}

// spelling holds brands and words that are not just capitalised.
var spelling = map[string]string{
	"3m": "3M", "abb": "ABB", "amd": "AMD", "ams": "ams", "avx": "AVX", "cui": "CUI", "epcos": "EPCOS",
	"ftdi": "FTDI", "hbm": "HBM", "ixys": "IXYS", "jst": "JST", "kemet": "KEMET", "nxp": "NXP",
	"onsemi": "onsemi", "osram": "OSRAM", "rohm": "ROHM", "schurter": "SCHURTER", "smc": "SMC",
	"stmicroelectronics": "STMicroelectronics", "tdk": "TDK", "te": "TE", "tdk-lambda": "TDK-Lambda",
	"traco": "TRACO", "wago": "WAGO", "xp": "XP",
}

// brandName turns "mean-well" into "Mean Well".
func brandName(slug string) string {
	slug = strings.ToLower(slug)
	if s, ok := spelling[slug]; ok {
		return s
	}
	words := strings.FieldsFunc(slug, func(r rune) bool { return r == '-' })
	for i, w := range words {
		if s, ok := spelling[w]; ok {
			words[i] = s
		} else {
			r := []rune(w)
			words[i] = strings.ToUpper(string(r[0])) + string(r[1:])
		}
	}
	return strings.Join(words, " ")
}
