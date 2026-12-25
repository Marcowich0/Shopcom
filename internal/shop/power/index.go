package power

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/match"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/lookup"
)

// index is the list of product links, one path per line, with the time it was made. It
// is about 3 MB and never changes once made. A search reads it from end to end, which
// takes some 50 ms and needs no other structure in memory.
type index struct {
	paths string
	made  time.Time
}

const (
	sitemap  = site + "/services/sitemap.xml"
	fileName = "power-products.gz"
	header   = "power-products 1 "
	// fewest is far below the 29,000 products seen, so that a broken list is noticed.
	fewest = 1000
)

var productList = regexp.MustCompile(`^/services/sitemap/products-\d+\.xml$`)

// download makes an index from the shop's public list of pages.
func download(ctx context.Context, client *fetch.Client) (*index, error) {
	lists, err := locations(ctx, client, sitemap)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	n := 0
	for _, list := range lists {
		if !strings.EqualFold(list.Hostname(), host) || !productList.MatchString(list.Path) {
			continue
		}
		links, err := locations(ctx, client, list.String())
		if err != nil {
			return nil, err
		}
		for _, u := range links {
			if productID(u) != "" {
				b.WriteString(u.EscapedPath())
				b.WriteByte('\n')
				n++
			}
		}
	}
	if n < fewest {
		return nil, fmt.Errorf("the product list of power.dk has only %d products", n)
	}
	return &index{paths: b.String(), made: time.Now()}, nil
}

// locations returns the links in a sitemap or a list of sitemaps.
func locations(ctx context.Context, client *fetch.Client, link string) ([]*url.URL, error) {
	res, err := client.Get(ctx, link, fetch.MaxBytes(fetch.LargeBody), fetch.Timeout(2*time.Minute))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Lists []string `xml:"sitemap>loc"`
		Pages []string `xml:"url>loc"`
	}
	if err := xml.Unmarshal(res.Body, &doc); err != nil {
		return nil, fmt.Errorf("read %s: %w", link, err)
	}
	var out []*url.URL
	for _, s := range append(doc.Lists, doc.Pages...) {
		if u, err := url.Parse(strings.TrimSpace(s)); err == nil {
			out = append(out, u)
		}
	}
	return out, nil
}

// save writes the index so that a half-written file is never read.
func (x *index) save(dir string) (err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, fileName+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	z := gzip.NewWriter(f)
	_, err = z.Write([]byte(header + strconv.FormatInt(x.made.Unix(), 10) + "\n" + x.paths))
	if err = errors.Join(err, z.Close(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, fileName))
}

// load reads a saved index.
func load(dir string) (*index, error) {
	f, err := os.Open(filepath.Join(dir, fileName))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	if _, err := bufio.NewReader(z).WriteTo(&b); err != nil {
		return nil, err
	}
	first, paths, _ := strings.Cut(b.String(), "\n")
	made, ok := strings.CutPrefix(first, header)
	seconds, err := strconv.ParseInt(made, 10, 64)
	if !ok || err != nil || paths == "" {
		return nil, fmt.Errorf("%s is not a product list", f.Name())
	}
	return &index{paths: paths, made: time.Unix(seconds, 0)}, nil
}

// maxResults is how many products a search in the index returns.
const maxResults = 10

// maxChecked is how many of the best links are looked at closely.
const maxChecked = 100

// share is how much of what the query says a link must have.
const share = 0.5

// search returns the products whose link fits q best. A link holds the name of the
// product, and often but not always its part number. Rare words count more than common
// ones, and the part number more than anything.
func (x *index) search(q shop.Query) []lookup.Candidate {
	wanted := map[string]bool{}
	for _, w := range words(slug(q.Brand + " " + q.Name)) {
		wanted[w] = true
	}
	// Words with a dash in them are apart in a link, so the part number is looked for on
	// its own.
	number := ""
	if match.SameMPN(q.MPN, q.MPN) {
		number = "-" + slug(strings.ReplaceAll(q.MPN, "/", "")) + "-"
		if len(number) < 7 || len(number) < 8 && strings.Trim(number, "-0123456789") == "" {
			number = "" // too short to mean only one thing
		}
		for _, w := range words(slug(q.MPN)) {
			delete(wanted, w)
		}
	}

	type hit struct {
		path   string
		words  []string
		number bool
		score  float64
	}
	var hits []hit
	count := map[string]int{}
	total := 0
	for path := range strings.Lines(x.paths) {
		path = strings.TrimSuffix(path, "\n")
		total++
		name := nameIn(path)
		h := hit{path: path, number: number != "" && strings.Contains("-"+name+"-", number)}
		for _, w := range words(name) {
			if wanted[w] && !slices.Contains(h.words, w) {
				h.words = append(h.words, w)
				count[w]++
			}
		}
		if h.number || len(h.words) >= 2 {
			hits = append(hits, h)
		}
	}

	weight := func(w string) float64 { return math.Log(float64(total+1) / float64(count[w]+1)) }
	most := 0.0
	for w := range wanted {
		// A word that no product has says nothing about this shop.
		if count[w] > 0 {
			most += weight(w)
		}
	}
	for i := range hits {
		for _, w := range hits[i].words {
			hits[i].score += weight(w)
		}
		if hits[i].number {
			hits[i].score += 2 * most
		}
	}
	hits = slices.DeleteFunc(hits, func(h hit) bool { return !h.number && h.score < share*most })
	slices.SortStableFunc(hits, func(a, b hit) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return len(a.path) - len(b.path)
	})
	// Both names are written the way links are, or 3.5 m and "35-m" would differ.
	like := shop.Query{MPN: q.MPN, Name: readable(slug(q.Brand + " " + q.Name))}
	var out []lookup.Candidate
	exact := false
	for _, h := range hits[:min(len(hits), maxChecked)] {
		if exact && !h.number {
			break // those with the part number come first
		}
		c := lookup.Candidate{ID: productPath.FindStringSubmatch(h.path)[1], URL: site + h.path, Name: readable(nameIn(h.path))}
		if h.number {
			c.MPN = q.MPN
		}
		branded := hasBrand(h.path, q.Brand)
		if !h.number && (q.Brand != "" && !branded ||
			match.Compare(like, shop.Product{Name: c.Name}).Verdict == match.Different) {
			continue
		}
		exact = exact || h.number && branded
		out = append(out, c)
		if len(out) == maxResults {
			break
		}
	}
	return out
}

// hasBrand reports whether a link names the brand, which nearly all of them do. The
// brand can be up to three words, and links are written without accents: "Kärcher" is
// "karcher".
func hasBrand(path, brand string) bool {
	plain := readable(slug(brand))
	all := strings.Split(nameIn(path), "-")
	for i := range all {
		for n := 1; n <= 3 && i+n <= len(all); n++ {
			if name := strings.Join(all[i:i+n], " "); match.SameBrand(name, brand) || match.SameBrand(name, plain) {
				return true
			}
		}
	}
	return false
}

// nameIn returns the part of a product path that names it.
func nameIn(path string) string {
	path = path[:strings.LastIndex(path, "/p-")]
	return path[strings.LastIndexByte(path, '/')+1:]
}

var danish = strings.NewReplacer("æ", "ae", "ø", "oe", "å", "aa", "é", "e", "è", "e", "ü", "u", "ö", "o", "ä", "a", "+", " plus ")

// slug writes a name the way the shop does in its links: "Rød kabel, 3,5 m" becomes
// "roed-kabel-35-m".
func slug(s string) string {
	var b strings.Builder
	for _, r := range danish.Replace(strings.ToLower(s)) {
		switch {
		case r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case strings.ContainsRune(".'’®™", r), r == ',':
		default:
			b.WriteByte('-')
		}
	}
	return strings.Join(strings.FieldsFunc(b.String(), func(r rune) bool { return r == '-' }), "-")
}

var units = map[string]bool{
	"gb": true, "tb": true, "mb": true, "mm": true, "cm": true, "m": true, "mah": true, "wh": true, "w": true, "v": true,
	"a": true, "kg": true, "g": true, "l": true, "ml": true, "hz": true,
}

// stop words are in too many names to tell anything.
var stop = map[string]bool{"og": true, "med": true, "til": true, "i": true, "the": true, "for": true, "with": true, "and": true, "in": true}

// words splits a slug, keeping a size and its unit together: "128-gb" is "128gb".
func words(slug string) []string {
	var out []string
	previous := ""
	for w := range strings.SplitSeq(slug, "-") {
		if units[w] && previous != "" && strings.Trim(previous, "0123456789") == "" {
			out[len(out)-1] += w
		} else if w != "" && !stop[w] {
			out = append(out, w)
		} else {
			w = ""
		}
		previous = w
	}
	return out
}

// colour words are turned back to Danish, which package match knows.
var colours = strings.NewReplacer(
	"-blaa-", " blå ", "-groen-", " grøn ", "-roed-", " rød ", "-graa-", " grå ", "-soelv-", " sølv ", "-lyseroed-", " lyserød ")

// readable turns the name in a link into words, to compare it with a real name.
func readable(name string) string {
	return strings.TrimSpace(strings.ReplaceAll(colours.Replace("-"+name+"-"), "-", " "))
}
