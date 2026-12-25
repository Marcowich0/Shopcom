package aliexpress

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const (
	camera = `<!doctype html><title></title>
<meta property="og:url" content="//www.aliexpress.com/item/1005009244465273.html?src=x&aff_platform=" />
<meta property="og:title" content="HBVCAM 8MP Camera Module IMX179 for Autodarts - AliExpress 44" />
<meta property="og:type" content="product" />
<meta property="og:image" content="https://ae-pic-a1.aliexpress-media.com/kf/Scc1c.jpg"/>`
	unused = `<!doctype html><title></title>
<meta property="og:url" content="?src=x&aff_platform=" /><meta property="og:title" content="" /><meta property="og:type" content="product" />`
)

const cameraURL = "https://www.aliexpress.com/item/1005009244465273.html"

func read(t *testing.T, link string) (shop.Product, error) {
	t.Helper()
	short := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to := "https://www.aliexpress.com/item/1005009244465273.html?aff_fcid=1&sk=_Ab12&terminal_id=2"
		switch r.URL.Path {
		case "/_home":
			to = "https://www.aliexpress.com/"
		case "/_captcha":
			to = "https://www.aliexpress.com/item/1005009244465273.html/_____tmd_____/punish?x5step=2"
		}
		http.Redirect(w, r, to, http.StatusFound)
	})
	c := New(fetchtest.New(t, fetchtest.Shops{
		"a.aliexpress.com":       short,
		"s.click.aliexpress.com": short,
		"www.aliexpress.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/item/1005009244465273.html":
				fetchtest.Page(camera).ServeHTTP(w, r)
			case "/item/3256809058150521.html":
				http.Redirect(w, r, cameraURL+"?gatewayAdapt=4itemAdapt", http.StatusFound)
			case "/item/1005000000000001.html":
				fetchtest.Page(unused).ServeHTTP(w, r)
			default:
				fetchtest.Page("<title>AliExpress</title>").ServeHTTP(w, r)
			}
		}),
	}))
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Handles(u) {
		t.Fatalf("Handles(%s) = false", link)
	}
	return c.Read(context.Background(), u)
}

func TestRead(t *testing.T) {
	for _, link := range []string{
		cameraURL,
		cameraURL + "?spm=a2g0o.productlist.main.1&algo_pvid=1&pdp_npi=6%40dis%21DKK#nav-review",
		"https://da.aliexpress.com/item/1005009244465273.html",
		"https://m.aliexpress.com/item/1005009244465273.html",
		"https://m.aliexpress.com/i/1005009244465273.html",
		"https://www.aliexpress.com/item/HBVCAM-Camera/1005009244465273.html",
		"https://www.aliexpress.us/item/3256809058150521.html",
		"https://star.aliexpress.com/share/share.htm?redirectUrl=https%3A%2F%2Fwww.aliexpress.com%2Fitem%2F1005009244465273.html%3Fsk%3D1",
		"https://a.aliexpress.com/_Ab12",
		"https://s.click.aliexpress.com/e/_Ab12",
	} {
		p, err := read(t, link)
		if !errors.Is(err, shop.ErrPartial) {
			t.Errorf("%s: %v", link, err)
			continue
		}
		if p.ShopID != ID || p.URL != cameraURL || p.Name != "HBVCAM 8MP Camera Module IMX179 for Autodarts" ||
			p.Image != "https://ae-pic-a1.aliexpress-media.com/kf/Scc1c.jpg" || p.Price != nil || p.FetchedAt.IsZero() {
			t.Errorf("%s: got %+v", link, p)
		}
	}
}

func TestReadFails(t *testing.T) {
	for link, want := range map[string]error{
		"https://www.aliexpress.com/item/1005000000000001.html": shop.ErrNotFound,
		"https://www.aliexpress.com/item/1005000000000002.html": shop.ErrNotProduct,
		"https://a.aliexpress.com/_home":                        shop.ErrNotProduct,
		"https://a.aliexpress.com/_captcha":                     shop.ErrBlocked,
	} {
		if p, err := read(t, link); !errors.Is(err, want) || p.Name != "" {
			t.Errorf("%s: %+v, %v, want %v", link, p, err, want)
		}
	}
}

func TestHandles(t *testing.T) {
	for link, want := range map[string]bool{
		"https://www.aliexpress.com/":                                     false,
		"https://www.aliexpress.com/w/wholesale-camera.html":              false,
		"https://www.aliexpress.com/store/1102345678":                     false,
		"https://a.aliexpress.com/":                                       false,
		"https://aliexpress.com.evil.example/item/1005009244465273.html":  false,
		"https://notaliexpress.com/item/1005009244465273.html":            false,
		"https://www.aliexpress.com/p/x?redirectUrl=https://evil.example": false,
		"https://de.aliexpress.com/item/1005009244465273.html?x=1":        true,
	} {
		u, _ := url.Parse(link)
		if got := New(nil).Handles(u); got != want {
			t.Errorf("Handles(%s) = %v", link, got)
		}
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"Camera - AliExpress 44":           "Camera",
		"Camera - AliExpress":              "Camera",
		"Camera | AliExpress":              "Camera",
		"Camera - Aliexpress.com":          "Camera",
		"Case for AliExpress camera - red": "Case for AliExpress camera - red",
		" - AliExpress":                    "",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}
