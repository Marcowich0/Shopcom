//go:build live

package aliexpress

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// The camera module from the spec.
func TestLive(t *testing.T) {
	c := New(fetch.New(fetch.Options{}))
	u, _ := url.Parse("https://www.aliexpress.com/item/1005009244465273.html?spm=a2g0o.x&algo_pvid=1")
	p, err := c.Read(context.Background(), u)
	if !errors.Is(err, shop.ErrPartial) {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.Name, "HBVCAM") || strings.Contains(p.Name, "AliExpress") || !strings.HasPrefix(p.Image, "https://") ||
		p.URL != "https://www.aliexpress.com/item/1005009244465273.html" {
		t.Errorf("got %+v", p)
	}
	t.Logf("%s, %s", p.Name, p.Image)
}
