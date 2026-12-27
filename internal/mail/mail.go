// Package mail turns a mail as it was sent into text that can be read. It does no I/O.
package mail

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

const (
	// maxText is how much of a mail is kept, in characters. Shops' mails are far shorter
	// once the markup is gone.
	maxText = 60_000
	// maxShown is how much of an address is written in the text. Those that count clicks
	// are very long, and say nothing.
	maxShown = 200
	maxLink  = 4000
	maxLinks = 500
	// Mails inside mails, and parts inside parts.
	maxDepth = 12
	maxParts = 200
)

// ErrNotMail means that something is not a mail at all.
var ErrNotMail = errors.New("this is not a mail")

// Message is a mail that was read.
type Message struct {
	// Key is the same each time the same mail arrives.
	Key           string
	From, Subject string
	At            time.Time // zero if the mail does not say
	// Text is what the mail says. A link is written as "[link 1: https://…]" after its
	// text, and is number 1 in Links.
	Text  string
	Links []string
	Cut   bool // the end of the text was left out
}

// Parse reads a mail in the format of RFC 5322. Mails are often a little broken, so it
// keeps what can be read of them.
func Parse(raw []byte) (Message, error) {
	m, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Message{}, fmt.Errorf("%w: %w", ErrNotMail, err)
	}
	if m.Header.Get("From") == "" && m.Header.Get("Subject") == "" {
		return Message{}, ErrNotMail
	}
	out := Message{From: decoded(m.Header.Get("From")), Subject: decoded(m.Header.Get("Subject"))}
	if at, err := m.Header.Date(); err == nil {
		out.At = at.UTC()
	}
	id := []byte(strings.TrimSpace(m.Header.Get("Message-Id")))
	if len(id) == 0 {
		id = raw
	}
	sum := sha256.Sum256(id)
	out.Key = hex.EncodeToString(sum[:])

	w := &writer{}
	w.part(textproto.MIMEHeader(m.Header), m.Body, 0)
	out.Text, out.Links = tidy(w.text.String()), w.links
	if r := []rune(out.Text); len(r) > maxText {
		out.Text, out.Cut = string(r[:maxText]), true
	}
	return out, nil
}

func decoded(s string) string {
	d := mime.WordDecoder{CharsetReader: charset.NewReaderLabel}
	if v, err := d.DecodeHeader(s); err == nil {
		s = v
	}
	return strings.Join(strings.Fields(strings.Map(visible, strings.ToValidUTF8(s, ""))), " ")
}

type writer struct {
	text  strings.Builder
	links []string
	parts int
}

func (w *writer) part(h textproto.MIMEHeader, body io.Reader, depth int) {
	if w.parts++; depth > maxDepth || w.parts > maxParts {
		return
	}
	kind, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil && kind == "" {
		kind = "text/plain"
	}
	if place, _, _ := mime.ParseMediaType(h.Get("Content-Disposition")); place == "attachment" && kind != "message/rfc822" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))) {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	}
	switch {
	case strings.HasPrefix(kind, "multipart/"):
		w.multipart(kind, params["boundary"], body, depth)
	case kind == "message/rfc822":
		if m, err := netmail.ReadMessage(body); err == nil {
			fmt.Fprintf(&w.text, "\n\nFrom: %s\nDate: %s\nSubject: %s\n\n", decoded(m.Header.Get("From")), decoded(m.Header.Get("Date")), decoded(m.Header.Get("Subject")))
			w.part(textproto.MIMEHeader(m.Header), m.Body, depth+1)
		}
	case kind == "text/html":
		// The parser stops at the end of what can be read, and keeps that.
		if doc, err := html.Parse(strings.NewReader(inUTF8(body, params["charset"]))); err == nil {
			w.html(doc)
		}
	case kind == "text/plain":
		w.plain(inUTF8(body, params["charset"]))
	}
}

func (w *writer) multipart(kind, boundary string, body io.Reader, depth int) {
	if boundary == "" {
		return
	}
	r := multipart.NewReader(body, boundary)
	// The versions of an alternative go from plain to rich. The last one that has text is
	// what the reader is meant to see, and only that has all links.
	var best *writer
	for {
		p, err := r.NextRawPart()
		if err != nil {
			break
		}
		if kind != "multipart/alternative" {
			w.text.WriteString("\n\n")
			w.part(p.Header, p, depth+1)
			continue
		}
		v := &writer{links: append([]string(nil), w.links...), parts: w.parts}
		v.part(p.Header, p, depth+1)
		w.parts = v.parts
		if strings.TrimSpace(v.text.String()) != "" {
			best = v
		}
	}
	if best != nil {
		w.text.WriteString(best.text.String())
		w.links = best.links
	}
}

// inUTF8 reads what can be read of a text.
func inUTF8(body io.Reader, label string) string {
	raw, _ := io.ReadAll(body)
	if label != "" {
		if r, err := charset.NewReaderLabel(label, bytes.NewReader(raw)); err == nil {
			if v, err := io.ReadAll(r); err == nil {
				raw = v
			}
		}
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD")
}

var address = regexp.MustCompile(`https?://[^\s<>"]+`)

func (w *writer) plain(s string) {
	last := 0
	for _, at := range address.FindAllStringIndex(s, -1) {
		link := strings.TrimRight(s[at[0]:at[1]], ".,;:!?)]}'")
		w.text.WriteString(s[last:at[0]])
		w.link(link)
		last = at[0] + len(link)
	}
	w.text.WriteString(s[last:])
}

// link writes an address, with its number.
func (w *writer) link(s string) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || len(s) > maxLink || len(w.links) >= maxLinks {
		return
	}
	w.links = append(w.links, s)
	shown := []rune(strings.ReplaceAll(s, "]", "%5D"))
	if len(shown) > maxShown {
		shown = append(shown[:maxShown], '…')
	}
	fmt.Fprintf(&w.text, "[link %d: %s]", len(w.links), string(shown))
}

func (w *writer) html(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		w.text.WriteString(strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == '\t' {
				return ' '
			}
			return r
		}, n.Data))
		return
	case html.ElementNode:
		switch n.DataAtom {
		case atom.Head, atom.Style, atom.Script, atom.Template, atom.Noscript:
			return
		case atom.Br:
			w.text.WriteString("\n")
		case atom.Img:
			w.text.WriteString(attribute(n, "alt"))
		}
	}
	block := n.Type == html.ElementNode && blocks[n.DataAtom]
	if block {
		w.text.WriteString("\n")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.html(c)
	}
	if n.DataAtom == atom.A {
		w.text.WriteString(" ")
		w.link(attribute(n, "href"))
	}
	if n.DataAtom == atom.Td || n.DataAtom == atom.Th {
		w.text.WriteString(" ")
	}
	if block {
		w.text.WriteString("\n")
	}
}

var blocks = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Tr: true, atom.Table: true, atom.Li: true, atom.Ul: true, atom.Ol: true, atom.H1: true, atom.H2: true,
	atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Blockquote: true, atom.Section: true, atom.Article: true, atom.Hr: true,
}

func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// visible maps characters that cannot be seen to none, and other spaces to a plain one.
func visible(r rune) rune {
	switch {
	case r == '\n':
		return r
	case unicode.IsSpace(r):
		return ' '
	case r == '\u034f' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
		return -1
	}
	return r
}

// tidy removes what is only there for the looks: characters that cannot be seen, and all
// but one empty line at a time.
func tidy(s string) string {
	s = strings.Map(visible, strings.ReplaceAll(s, "\r\n", "\n"))
	var lines []string
	for l := range strings.SplitSeq(s, "\n") {
		l = strings.Join(strings.Fields(l), " ")
		if l != "" || len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, l)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
