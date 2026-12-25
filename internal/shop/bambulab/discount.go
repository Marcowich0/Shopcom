package bambulab

import (
	"encoding/json"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/Marcowich0/Shopcom/internal/extract"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

// discounts returns the listed quantity prices of each variant, by its number.
//
// They are not in the JSON-LD, but in the data the page brings for its own scripts: the
// variant has "gradientDiscountSkus", a list of prices with the number of units they
// start at. The data is in rows, "120:["$121","$122"]", that can refer to each other. If
// the store changes this, there are no quantity prices and the ordinary price counts.
func discounts(page *extract.Page) map[string][]shop.QuantityPrice {
	all := rows(pageData(page))
	out := map[string][]shop.QuantityPrice{}
	for _, row := range all {
		if strings.Contains(row, `"gradientDiscountSkus"`) {
			collect(all, decode(row), out)
		}
	}
	return out
}

// pageData joins the pieces the data comes in: self.__next_f.push([1,"…"]).
func pageData(page *extract.Page) string {
	var b strings.Builder
	for _, script := range page.Find(func(n *html.Node) bool { return n.DataAtom == atom.Script && n.FirstChild != nil }) {
		code, ok := strings.CutPrefix(strings.TrimSpace(script.FirstChild.Data), "self.__next_f.push(")
		if !ok {
			continue
		}
		var piece []any
		if json.Unmarshal([]byte(strings.TrimRight(code, ");")), &piece) == nil && len(piece) == 2 {
			s, _ := piece[1].(string)
			b.WriteString(s)
		}
	}
	return b.String()
}

// rows splits the data into its rows, by their names. A row is "<name>:<JSON>" and a line
// break, or "<name>:T<size>,<text>", which is left out.
func rows(data string) map[string]string {
	out := map[string]string{}
	for data != "" {
		name, rest, _ := strings.Cut(data, ":")
		if text, ok := strings.CutPrefix(rest, "T"); ok {
			size, text, _ := strings.Cut(text, ",")
			if n, err := strconv.ParseUint(size, 16, 31); err == nil && int(n) <= len(text) {
				data = text[n:]
				continue
			}
		}
		out[name], data, _ = strings.Cut(rest, "\n")
	}
	return out
}

func decode(row string) any {
	d := json.NewDecoder(strings.NewReader(row))
	d.UseNumber() // prices are never floats
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}

// collect looks through v for variants with quantity prices.
func collect(all map[string]string, v any, out map[string][]shop.QuantityPrice) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			collect(all, x, out)
		}
	case map[string]any:
		if id, ok := v["id"].(string); ok && v["gradientDiscountSkus"] != nil {
			if steps := quantityPrices(all, v["gradientDiscountSkus"]); len(steps) > 0 {
				out[id] = steps
			}
			return
		}
		for _, x := range v {
			collect(all, x, out)
		}
	}
}

func quantityPrices(all map[string]string, v any) []shop.QuantityPrice {
	list, _ := follow(all, v).([]any)
	var out []shop.QuantityPrice
	for _, x := range list {
		step, _ := follow(all, x).(map[string]any)
		from, _ := step["thresholdValue"].(json.Number)
		price, _ := step["gradientDiscountPrice"].(json.Number)
		n, err := strconv.Atoi(from.String())
		if err != nil || n < 2 || len(out) > 0 && n <= out[len(out)-1].From {
			continue
		}
		if m, err := extract.ParseDecimal(price.String(), "EUR"); err == nil && m.Minor > 0 {
			out = append(out, shop.QuantityPrice{From: n, Price: m})
		}
	}
	return out
}

// follow returns the row that "$120" stands for, and other values as they are.
func follow(all map[string]string, v any) any {
	if s, ok := v.(string); ok {
		if name, ok := strings.CutPrefix(s, "$"); ok {
			return decode(all[name])
		}
	}
	return v
}
