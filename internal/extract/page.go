// Package extract reads product data out of shop pages. It does no I/O and trusts
// nothing on the page: links are only returned if they are http or https.
//
// Most connectors need just this:
//
//	page, err := extract.Parse(res.Body, res.URL)
//	product, err := page.ShopProduct() // JSON-LD, else microdata, else OpenGraph
//
// ShopProduct fills everything but ShopID and FetchedAt. A connector then corrects
// what its shop does differently, with the lower layers:
//
//   - Page.Product and Page.Products give the parsed structured data with every
//     offer and variant, and Page.OpenGraph the same from meta tags.
//   - Page.JSONLD and Page.Microdata give the raw objects, both as Object.
//   - Page.Find, Text, Attr, HasClass and Page.Links walk the HTML.
//   - ParsePrice reads a price written for people ("1.234,50 kr."), ParseDecimal one
//     written for machines ("1234.50"), ParseStock an availability, CleanURL removes
//     tracking parameters.
//
// Prices never pass through a float.
package extract

import (
	"bytes"
	"math"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Page is a parsed HTML page.
type Page struct {
	// Root is the document node.
	Root *html.Node
	// URL is where the page was fetched.
	URL *url.URL

	base   *url.URL
	jsonLD []Object
	byID   map[string]Object
	left   int // how many more objects Objects may return, see maxObjects
}

// Parse reads body, which must be UTF-8, fetched from u.
func Parse(body []byte, u *url.URL) (*Page, error) {
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	p := &Page{Root: root, URL: u, base: u, left: maxObjects}
	if b := p.Find(func(n *html.Node) bool { return n.DataAtom == atom.Base && Attr(n, "href") != "" }); len(b) > 0 {
		if abs, err := u.Parse(Attr(b[0], "href")); err == nil && abs.Host != "" {
			p.base = abs
		}
	}
	p.readJSONLD()
	return p, nil
}

// Find returns the elements for which match is true, in page order.
func (p *Page) Find(match func(*html.Node) bool) []*html.Node { return Find(p.Root, match) }

// Find returns the elements under root, itself included, for which match is true.
func Find(root *html.Node, match func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	if root.Type == html.ElementNode && match(root) {
		out = append(out, root)
	}
	for n := range root.Descendants() {
		if n.Type == html.ElementNode && match(n) {
			out = append(out, n)
		}
	}
	return out
}

// Attr returns the value of an attribute, or "".
func Attr(n *html.Node, key string) string {
	v, _ := attr(n, key)
	return v
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return strings.TrimSpace(a.Val), true
		}
	}
	return "", false
}

// HasClass reports whether class is one of n's classes.
func HasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(Attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

// Text returns the visible text under n on one line. Table cells, list items and
// other blocks are separated by a space.
func Text(n *html.Node) string {
	var b strings.Builder
	writeText(&b, n, math.MaxInt)
	return squeeze(b.String())
}

// Text returns the visible text of the whole page on one line.
func (p *Page) Text() string { return Text(p.Root) }

// writeText writes about limit bytes at most.
func writeText(b *strings.Builder, n *html.Node, limit int) {
	if b.Len() >= limit {
		return
	}
	switch n.Type {
	case html.TextNode:
		b.WriteString(n.Data[:min(len(n.Data), limit-b.Len())])
		return
	case html.ElementNode:
		switch n.DataAtom {
		case atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Head:
			return
		case atom.Sup:
			// 351<sup>95</sup> is how shops write 351,95.
			if endsInDigit(b.String()) && twoDigits.MatchString(Text(n)) {
				b.WriteByte(',')
			}
		}
	}
	block := n.Type == html.ElementNode && !inline[n.DataAtom]
	if block {
		b.WriteByte(' ')
	}
	for c := range n.ChildNodes() {
		writeText(b, c, limit)
	}
	if block {
		b.WriteByte(' ')
	}
}

var twoDigits = regexp.MustCompile(`^[0-9]{2}$`)

func endsInDigit(s string) bool { return s != "" && '0' <= s[len(s)-1] && s[len(s)-1] <= '9' }

var inline = map[atom.Atom]bool{
	atom.A: true, atom.Abbr: true, atom.B: true, atom.Bdi: true, atom.Em: true, atom.Font: true, atom.I: true,
	atom.Label: true, atom.Mark: true, atom.S: true, atom.Small: true, atom.Span: true,
	atom.Strong: true, atom.Sub: true, atom.Sup: true, atom.U: true, atom.Wbr: true, atom.Data: true,
}

// squeeze turns every run of white space, also non-breaking, into one space.
func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

// Link is an <a> on a page.
type Link struct {
	URL  *url.URL
	Text string
	Node *html.Node
}

// Links returns the http and https links on the page, made absolute.
func (p *Page) Links() []Link {
	var out []Link
	for _, n := range p.Find(func(n *html.Node) bool { return n.DataAtom == atom.A }) {
		href, ok := attr(n, "href")
		if !ok {
			continue
		}
		if u := p.resolve(href); u != nil {
			out = append(out, Link{URL: u, Text: Text(n), Node: n})
		}
	}
	return out
}

// Meta returns the content of the first meta tag that has one of names as its
// property or name. Earlier names win.
func (p *Page) Meta(names ...string) string {
	metas := p.Find(func(n *html.Node) bool { return n.DataAtom == atom.Meta })
	for _, name := range names {
		for _, n := range metas {
			if strings.EqualFold(Attr(n, "property"), name) || strings.EqualFold(Attr(n, "name"), name) {
				if c := squeeze(Attr(n, "content")); c != "" {
					return c
				}
			}
		}
	}
	return ""
}

// Canonical returns the page's own address without tracking parameters: its
// canonical link if that is a page at the same shop, else the address it was
// fetched from.
func (p *Page) Canonical() *url.URL {
	for _, n := range p.Find(func(n *html.Node) bool { return n.DataAtom == atom.Link }) {
		if !strings.EqualFold(Attr(n, "rel"), "canonical") {
			continue
		}
		// A canonical link to the front page is a common mistake.
		if u := p.resolve(Attr(n, "href")); u != nil && sameShop(u, p.URL) && len(u.Path) > 1 {
			return CleanURL(u)
		}
	}
	return CleanURL(p.URL)
}

func sameShop(a, b *url.URL) bool {
	host := func(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") }
	return host(a) == host(b)
}

// resolve makes ref absolute. It returns nil unless the result is http or https.
func (p *Page) resolve(ref string) *url.URL {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	u, err := p.base.Parse(ref)
	if err != nil {
		return nil
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	if u.Host == "" {
		// "https:/images/1.jpg", which browsers read as a path on the same host.
		u.Host = p.base.Host
	}
	return u
}

func (p *Page) resolveString(ref string) string {
	if u := p.resolve(ref); u != nil {
		return u.String()
	}
	return ""
}

var trackingParams = map[string]bool{
	"_ga": true, "_gl": true, "_kx": true, "awc": true, "cjevent": true, "dclid": true, "epik": true,
	"fbclid": true, "gad_campaignid": true, "gad_source": true, "gbraid": true, "gclid": true, "gclsrc": true,
	"igshid": true, "irclickid": true, "msclkid": true, "scm": true, "spm": true, "srsltid": true,
	"tduid": true, "ttclid": true, "twclid": true, "wbraid": true, "yclid": true,
}

// CleanURL returns a copy of u without its fragment and known tracking parameters.
// Other parameters stay, in order, since they can select a variant. So does the
// fragment that ShopProduct adds for the same purpose.
func CleanURL(u *url.URL) *url.URL {
	c := *u
	if !strings.HasPrefix(c.Fragment, variantKey) {
		c.Fragment, c.RawFragment = "", ""
	}
	c.RawQuery = keepParams(c.RawQuery, func(key, _ string) bool {
		key = strings.ToLower(key)
		return !trackingParams[key] && !strings.HasPrefix(key, "utm_") && !strings.HasPrefix(key, "aff_")
	})
	c.ForceQuery = false
	return &c
}

// keepParams returns the parameters of a query for which keep is true, in order.
func keepParams(query string, keep func(key, value string) bool) string {
	var out []string
	for _, pair := range strings.Split(query, "&") {
		key, value, _ := strings.Cut(pair, "=")
		if v, err := url.QueryUnescape(value); err == nil {
			value = v
		}
		if pair != "" && keep(key, value) {
			out = append(out, pair)
		}
	}
	return strings.Join(out, "&")
}
