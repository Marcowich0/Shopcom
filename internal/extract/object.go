package extract

import (
	"encoding/json"
	"html"
	"io"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	// Objects can refer to each other, so a small page could describe millions of
	// offers. These limits are far above what any real product page has.

	// maxObjects is how many objects are followed for one reading of the products.
	maxObjects = 20_000
	// maxList and maxText cut lists and texts in the data.
	maxList = 1000
	maxText = 10_000
)

// Object is one schema.org object, from JSON-LD or microdata. Values are string,
// Visible, json.Number, bool, nil, []any or map[string]any. Its types are under "@type".
type Object map[string]any

// Visible is a microdata value that is the text people see on the page, and not an
// attribute made for machines. "2.843" is then 2843.
type Visible string

// Is reports whether o has one of the given schema.org types, such as "Product".
func (o Object) Is(types ...string) bool {
	for _, v := range list(o["@type"]) {
		s, _ := v.(string)
		s = lastSegment(s)
		for _, t := range types {
			if strings.EqualFold(s, t) {
				return true
			}
		}
	}
	return false
}

// Text returns the first text or number under key as clean text, or "".
func (o Object) Text(key string) string {
	for _, v := range list(o[key]) {
		if s := scalar(v); s != "" {
			return s
		}
	}
	return ""
}

// Objects returns the objects under key, whether there is one or a list.
// References to other objects are not followed; Page.Objects does that.
func (o Object) Objects(key string) []Object {
	var out []Object
	for _, v := range list(o[key]) {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// Objects returns the objects of o under key. An object that is only a reference,
// {"@id": "..."}, is replaced by the JSON-LD object with that ID. After maxObjects it
// returns nothing.
func (p *Page) Objects(o Object, key string) []Object {
	out := o.Objects(key)
	out = out[:min(len(out), p.left)]
	p.left -= len(out)
	for i, c := range out {
		out[i] = p.follow(c)
	}
	return out
}

func (p *Page) follow(o Object) Object {
	id, ok := o["@id"].(string)
	if !ok {
		return o
	}
	for k := range o {
		if k != "@id" && k != "@type" {
			return o
		}
	}
	if target, ok := p.byID[id]; ok {
		return target
	}
	return o
}

func list(v any) []any {
	switch v := v.(type) {
	case nil:
		return nil
	case []any:
		return v
	}
	return []any{v}
}

func scalar(v any) string {
	switch v := v.(type) {
	case string:
		return clean(v)
	case Visible:
		return clean(string(v))
	case json.Number:
		return v.String()
	case map[string]any: // {"@value": "...", "@language": "da"}
		if s, ok := v["@value"].(string); ok {
			return clean(s)
		}
	}
	return ""
}

// clean undoes HTML escaping, which is common inside JSON, and tidies white space.
func clean(s string) string { return squeeze(html.UnescapeString(s)) }

// lastSegment turns "https://schema.org/InStock" and "schema:InStock" into "InStock".
func lastSegment(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	return s[strings.LastIndexAny(s, "/#:")+1:]
}

// JSONLD returns the JSON-LD objects on the page: the top-level ones and those in
// lists, in @graph and in mainEntity.
func (p *Page) JSONLD() []Object { return p.jsonLD }

func (p *Page) readJSONLD() {
	p.byID = map[string]Object{}
	scripts := p.Find(func(n *xhtml.Node) bool {
		t, _, _ := strings.Cut(strings.ToLower(Attr(n, "type")), ";")
		return n.DataAtom == atom.Script && strings.TrimSpace(t) == "application/ld+json"
	})
	for _, n := range scripts {
		if n.FirstChild == nil {
			continue
		}
		for _, v := range decodeSloppy(n.FirstChild.Data) {
			v = shorten(v)
			p.indexIDs(v)
			p.jsonLD = flatten(p.jsonLD, v)
		}
	}
}

// shorten cuts long lists and texts anywhere in v.
func shorten(v any) any {
	switch v := v.(type) {
	case string:
		if len(v) > maxText {
			return strings.ToValidUTF8(v[:maxText], "")
		}
	case []any:
		v = v[:min(len(v), maxList)]
		for i := range v {
			v[i] = shorten(v[i])
		}
		return v
	case map[string]any:
		for k := range v {
			v[k] = shorten(v[k])
		}
	}
	return v
}

// indexIDs remembers every object that has an @id and more than that.
func (p *Page) indexIDs(v any) {
	switch v := v.(type) {
	case []any:
		for _, c := range v {
			p.indexIDs(c)
		}
	case map[string]any:
		if id, ok := v["@id"].(string); ok && len(v) > len(p.byID[id]) {
			p.byID[id] = v
		}
		for _, c := range v {
			p.indexIDs(c)
		}
	}
}

// flatten appends the objects in v to out.
func flatten(out []Object, v any) []Object {
	switch v := v.(type) {
	case []any:
		for _, c := range v {
			out = flatten(out, c)
		}
	case map[string]any:
		o := Object(v)
		if _, ok := o["@graph"]; !ok || o["@type"] != nil {
			out = append(out, o)
		}
		out = flatten(out, o["@graph"])
		out = flatten(out, o["mainEntity"])
	}
	return out
}

// decodeSloppy decodes the JSON values in a script. Shops write them by hand in
// templates, so if it is not valid JSON the usual mistakes are repaired first. It
// returns what could be read.
func decodeSloppy(s string) []any {
	s = strings.TrimSpace(s)
	for _, wrap := range []string{"<!--", "//<![CDATA[", "/*<![CDATA[*/", "<![CDATA["} {
		s = strings.TrimSpace(strings.TrimPrefix(s, wrap))
	}
	for _, wrap := range []string{"-->", "//]]>", "/*]]>*/", "]]>", "//", ";"} {
		s = strings.TrimSpace(strings.TrimSuffix(s, wrap))
	}
	out, err := decodeAll(s)
	if err == nil {
		return out
	}
	if out, err = decodeAll(repair(s)); err == nil {
		return out
	}
	if unescaped, err := decodeAll(repair(html.UnescapeString(s))); err == nil {
		return unescaped
	}
	return out
}

func decodeAll(s string) ([]any, error) {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var out []any
	for {
		var v any
		if err := d.Decode(&v); err == io.EOF {
			return out, nil
		} else if err != nil {
			return out, err
		}
		out = append(out, v)
	}
}

// repair fixes raw control characters and bad escapes inside strings, and comments
// and trailing commas outside them.
func repair(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inString := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			switch {
			case c == '"':
				inString = false
				b.WriteByte(c)
			case c == '\\' && i+1 < len(s):
				i++
				if strings.IndexByte(`"\/bfnrtu`, s[i]) >= 0 {
					b.WriteByte('\\')
				}
				if s[i] < ' ' {
					b.WriteByte(' ')
				} else {
					b.WriteByte(s[i])
				}
			case c < ' ':
				b.WriteByte(' ')
			default:
				b.WriteByte(c)
			}
			continue
		}
		rest := s[i:]
		switch {
		case c == '"':
			inString = true
			b.WriteByte(c)
		case strings.HasPrefix(rest, "<!--"):
			i += skipTo(rest, "-->")
		case strings.HasPrefix(rest, "/*"):
			i += skipTo(rest, "*/")
		case c == ',' && closes(rest[1:]):
			// Drop it.
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// closes reports whether the next thing in s is the end of an object or list.
func closes(s string) bool {
	for i := range len(s) {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
		case '}', ']':
			return true
		default:
			return false
		}
	}
	return false
}

// skipTo returns the index of the last byte of end in s, or of s if end is missing.
func skipTo(s, end string) int {
	if i := strings.Index(s, end); i >= 0 {
		return i + len(end) - 1
	}
	return len(s) - 1
}

// Microdata returns the top-level microdata items (itemscope) on the page and those
// in their mainEntity, in the same form as JSON-LD.
func (p *Page) Microdata() []Object {
	var out []Object
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			_, scope := attr(n, "itemscope")
			_, prop := attr(n, "itemprop")
			if scope && !prop {
				out = flatten(out, microdataItem(n))
			}
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(p.Root)
	return out
}

func microdataItem(scope *xhtml.Node) map[string]any {
	o := map[string]any{}
	var types []any
	for _, t := range strings.Fields(Attr(scope, "itemtype")) {
		types = append(types, t)
	}
	if types != nil {
		o["@type"] = types
	}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		for c := range n.ChildNodes() {
			if c.Type != xhtml.ElementNode {
				continue
			}
			_, nested := attr(c, "itemscope")
			if names := strings.Fields(Attr(c, "itemprop")); len(names) > 0 {
				var v any
				if nested {
					v = microdataItem(c)
				} else {
					v = microdataValue(c)
				}
				for _, name := range names {
					if old, ok := o[name]; ok {
						o[name] = append(list(old), v)
					} else {
						o[name] = v
					}
				}
			}
			if !nested {
				walk(c)
			}
		}
	}
	walk(scope)
	return o
}

func microdataValue(n *xhtml.Node) any {
	// content is only standard on <meta>, but shops use it everywhere.
	if v, ok := attr(n, "content"); ok {
		return v
	}
	key := ""
	switch n.DataAtom {
	case atom.Img, atom.Source, atom.Video, atom.Audio, atom.Embed, atom.Iframe:
		key = "src"
	case atom.A, atom.Link, atom.Area:
		key = "href"
	case atom.Object:
		key = "data"
	case atom.Data, atom.Meter:
		key = "value"
	case atom.Time:
		key = "datetime"
	}
	if v, ok := attr(n, key); ok {
		return v
	}
	var b strings.Builder
	writeText(&b, n, maxText)
	return Visible(squeeze(strings.ToValidUTF8(b.String(), "")))
}
