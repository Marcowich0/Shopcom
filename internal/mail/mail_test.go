package mail

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func parse(t *testing.T, lines ...string) Message {
	t.Helper()
	m, err := Parse([]byte(strings.Join(lines, "\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestShopMail(t *testing.T) {
	long := "https://click.shop.example/?u=" + strings.Repeat("a", 900)
	m := parse(t,
		"From: =?utf-8?q?Den_Gr=C3=B8nne_Butik?= <post@shop.example>",
		"Subject: =?iso-8859-1?q?Din_pakke_er_p=E5_vej?=",
		"Date: Thu, 24 Dec 2026 10:15:00 +0100",
		"Message-ID: <1@shop.example>",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="out"`,
		"", "--out",
		`Content-Type: multipart/alternative; boundary="in"`,
		"", "--in",
		"Content-Type: text/plain; charset=utf-8", "", "The plain version",
		"--in",
		"Content-Type: text/html; charset=iso-8859-1",
		"Content-Transfer-Encoding: quoted-printable", "",
		"<html><head><title>no</title><style>p{color:red}</style></head><body>",
		"<table><tr><td>Tracking</td><td>00370&zwnj; 7300</td></tr></table>",
		"<p>P=E5 vej til dig&nbsp;nu.<br>Hilsen</p>",
		`<a href=3D"https://gls.example/track?n=3D1&amp;x=3D[2]"><img alt=3D"Track it"></a>`,
		`<a href=3D"`+strings.Replace(long, "=", "=3D", 1)+`">More</a> <a href=3D"javascript:alert(1)">Bad</a> <a href=3D"mailto:x@y.example">Mail</a>`,
		"<script>evil()</script></body></html>",
		"--in--", "", "--out",
		"Content-Type: application/pdf", "Content-Disposition: attachment; filename=x.pdf", "", "PDFDATA",
		"--out", "Content-Type: text/plain", `Content-Disposition: attachment; filename="terms.txt"`, "", "TERMS",
		"--out--", "")
	if m.From != "Den Grønne Butik <post@shop.example>" || m.Subject != "Din pakke er på vej" || !m.At.Equal(time.Date(2026, 12, 24, 9, 15, 0, 0, time.UTC)) {
		t.Errorf("%q %q %v", m.From, m.Subject, m.At)
	}
	want := "Tracking 00370 7300\n\nPå vej til dig nu.\nHilsen\nTrack it [link 1: https://gls.example/track?n=1&x=[2%5D] More [link 2: " + long[:maxShown] + "…] Bad Mail"
	if m.Text != want {
		t.Errorf("text:\n%s\nwant:\n%s", m.Text, want)
	}
	if !slices.Equal(m.Links, []string{"https://gls.example/track?n=1&x=[2]", long}) {
		t.Errorf("links: %q", m.Links)
	}
}

func TestPlainMail(t *testing.T) {
	m := parse(t, "From: a@b.example", "Subject: Hi", "", "See (https://a.example/x). Again: https://b.example/?q=1,", "", "", "", "bye")
	if want := "See ([link 1: https://a.example/x]). Again: [link 2: https://b.example/?q=1],\n\nbye"; m.Text != want {
		t.Errorf("%q", m.Text)
	}
	if !m.At.IsZero() {
		t.Error(m.At)
	}
}

func TestForwardedAsAttachment(t *testing.T) {
	inner := "From: shop@a.example\r\nSubject: Sent\r\nContent-Type: text/html\r\n\r\n<p>Number 42</p>"
	m := parse(t, "From: me@b.example", "Subject: Fwd", `Content-Type: multipart/mixed; boundary=x`, "",
		"--x", "Content-Type: message/rfc822", "Content-Disposition: attachment", "Content-Transfer-Encoding: base64", "",
		base64.StdEncoding.EncodeToString([]byte(inner)), "--x--", "")
	if !strings.Contains(m.Text, "Subject: Sent") || !strings.Contains(m.Text, "Number 42") {
		t.Errorf("%q", m.Text)
	}
}

func TestSameMailHasTheSameKey(t *testing.T) {
	head := []string{"From: a@b.example", "Message-ID: <x@b.example>"}
	a, b := parse(t, append(head, "", "one")...), parse(t, append([]string{"Received: from elsewhere"}, append(head, "", "two")...)...)
	other := parse(t, "From: a@b.example", "", "one")
	if a.Key != b.Key || a.Key == other.Key || other.Key == "" {
		t.Error(a.Key, b.Key, other.Key)
	}
}

func TestBrokenMails(t *testing.T) {
	for _, s := range []string{"", "hello", "\r\n\r\nbody", "X-Only: 1\r\n\r\nbody"} {
		if _, err := Parse([]byte(s)); !errors.Is(err, ErrNotMail) {
			t.Errorf("%q: %v", s, err)
		}
	}
	// Cut off in the middle, an unknown charset, no boundary, and no type.
	for _, s := range []string{
		"Content-Type: multipart/mixed; boundary=x\r\n\r\n--x\r\nContent-Type: text/plain\r\n\r\nstill here",
		"Content-Type: text/plain; charset=nonsense\r\n\r\nstill here \xff",
		"Content-Type: ;;\r\n\r\nstill here",
		"Content-Transfer-Encoding: quoted-printable\r\n\r\nstill here =zz",
	} {
		if m := parse(t, "From: a@b.example", s); !strings.HasPrefix(m.Text, "still here") {
			t.Errorf("%q: %q", s, m.Text)
		}
	}
	parse(t, "From: a@b.example", "Content-Type: multipart/mixed", "", "nothing")
}

func TestLimits(t *testing.T) {
	m := parse(t, "From: a@b.example", "", strings.Repeat("æ ", maxText))
	if n := len([]rune(m.Text)); n != maxText || !m.Cut {
		t.Error(n, m.Cut)
	}
	deep := "From: a@b.example\r\n"
	for range 500 {
		deep += "Content-Type: message/rfc822\r\n\r\nFrom: a@b.example\r\n"
	}
	if m := parse(t, deep+"\r\nbottom"); strings.Contains(m.Text, "bottom") {
		t.Error("there is no end to mails in mails")
	}
	// The parser of web pages must not be brought down by one that goes very deep.
	parse(t, "From: a@b.example", "Content-Type: text/html", "", strings.Repeat("<div>", 100_000)+"x")
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("From: a@b.example\r\nContent-Type: multipart/alternative; boundary=x\r\n\r\n--x\r\nContent-Type: text/html\r\n\r\n<a href='https://a.example'>x</a>\r\n--x--"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		m, err := Parse(raw)
		if err == nil && m.Key == "" {
			t.Error("no key")
		}
	})
}
