//go:build e2e

package fakeshops

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// A shape is a rounded box, or a ring if hole is set. The picture is 1 wide and high.
type shape struct {
	x, y, w, h float64 // the middle, and half the size
	round      float64
	hole       float64 // the radius of the hole of a ring
	shade      float64 // darker than the colour of the product if below 0, else lighter
}

var drawings = map[string][]shape{
	"card":   {{.5, .5, .23, .3, .04, 0, -.12}, {.5, .42, .23, .14, .02, 0, -.75}, {.5, .72, .16, .02, .01, 0, -.35}},
	"plug":   {{.5, .5, .27, .27, .12, 0, -.06}, {.5, .5, .17, .17, .17, 0, -.18}, {.44, .5, .02, .02, .02, 0, -.8}, {.56, .5, .02, .02, .02, 0, -.8}},
	"drive":  {{.5, .5, .25, .34, .03, 0, 0}, {.5, .42, .2, .2, .02, 0, .7}, {.5, .3, .2, .05, .01, 0, -.6}, {.5, .76, .14, .015, .01, 0, -.4}},
	"supply": {{.5, .5, .36, .2, .02, 0, 0}, {.38, .5, .18, .13, .02, 0, -.25}, {.76, .5, .06, .15, .01, 0, -.7}, {.38, .5, .14, .01, .01, 0, -.6}},
	"mouse":  {{.5, .52, .19, .3, .19, 0, 0}, {.5, .36, .02, .07, .02, 0, .35}, {.3, .56, .03, .09, .03, 0, .12}},
	"cable":  {{.5, .5, .32, .32, .32, .27, 0}, {.5, .5, .24, .24, .24, .2, .1}, {.76, .78, .05, .1, .02, 0, .2}, {.76, .9, .03, .04, .01, 0, .7}},
	"board":  {{.5, .5, .36, .25, .03, 0, 0}, {.45, .47, .09, .09, .01, 0, -.75}, {.68, .4, .06, .06, .01, 0, -.6}, {.78, .62, .07, .06, .01, 0, .75}, {.42, .28, .26, .015, .01, 0, -.8}},
	"spool":  {{.5, .5, .36, .36, .36, .1, -.45}, {.5, .5, .31, .31, .31, .14, 0}, {.5, .5, .25, .25, .25, .235, -.12}},
	"camera": {{.5, .5, .24, .24, .02, 0, 0}, {.5, .5, .15, .15, .15, 0, -.7}, {.5, .5, .08, .08, .08, 0, -.4}, {.46, .46, .025, .025, .025, 0, .8}},
}

// picture plays the shops' picture servers. The name is what to draw and its colour.
func picture(_ context.Context, link string, _ ...fetch.Option) (*fetch.Response, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	name, hex, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".png"), "-")
	var base color.RGBA
	if _, err := fmt.Sscanf(hex, "%02x%02x%02x", &base.R, &base.G, &base.B); err != nil || drawings[name] == nil {
		return nil, shop.ErrNotFound
	}
	var out bytes.Buffer
	if err := png.Encode(&out, draw(drawings[name], base)); err != nil {
		return nil, err
	}
	return &fetch.Response{URL: u, Status: http.StatusOK, Header: http.Header{}, ContentType: "image/png", Body: out.Bytes()}, nil
}

func draw(shapes []shape, base color.RGBA) image.Image {
	const size = 480
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for py := range size {
		for px := range size {
			c := [3]float64{255, 255, 255}
			x, y := (float64(px)+.5)/size, (float64(py)+.5)/size
			for _, s := range shapes {
				cover := min(max(.5-s.distance(x, y)*size, 0), 1)
				for i, v := range []uint8{base.R, base.G, base.B} {
					to, amount := 255.0, s.shade
					if s.shade < 0 {
						to, amount = 0, -s.shade
					}
					c[i] += (float64(v)*(1-amount) + to*amount - c[i]) * cover
				}
			}
			img.SetRGBA(px, py, color.RGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255})
		}
	}
	return img
}

// distance is how far a point is outside the edge.
func (s shape) distance(x, y float64) float64 {
	dx, dy := math.Abs(x-s.x)-s.w+s.round, math.Abs(y-s.y)-s.h+s.round
	d := math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0) - s.round
	if s.hole > 0 {
		d = max(d, s.hole-math.Hypot(x-s.x, y-s.y))
	}
	return d
}
