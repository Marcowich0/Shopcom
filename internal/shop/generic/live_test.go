//go:build live

package generic

import (
	"context"
	"net/url"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
)

func TestLive(t *testing.T) {
	c := New(fetch.New(fetch.Options{}))
	for _, link := range []string{
		"https://let-elektronik.dk/arduino-starter-kit",
		"https://www.harald-nyborg.dk/branford-startkabler-16-mm-x-3-m",
		"https://www.coolshop.dk/produkt/beyerdynamic-dt-770-pro-80-ohms-hovedtelefon/AG9V3U/",
		"https://www.matas.dk/prada-paradigme-eau-de-parfum-150-ml-refill",
		"https://www.cykelpartner.dk/cykelhjelme-boernjunior/seven---cykelhjelm-med-in-mold---str-52-56-cm?variant=SEVEN-9077",
	} {
		u, _ := url.Parse(link)
		p, err := c.Read(context.Background(), u)
		if err != nil {
			t.Errorf("%s: %v", link, err)
			continue
		}
		if p.Price == nil || p.Price.Currency != "DKK" || p.Name == "" || p.Image == "" || p.ShopID != ShopID(u) {
			t.Errorf("%s: got %+v", link, p)
			continue
		}
		t.Logf("%s: %s, %s, %d øre, shipping %v, %s, %q, EAN %s, MPN %s, %s", p.ShopID, p.Name, p.Variant, p.Price.Minor, p.Shipping, p.Stock, p.Delivery, p.EAN, p.MPN, p.URL)
	}
}
