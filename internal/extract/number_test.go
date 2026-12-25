package extract

import (
	"errors"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

func TestParsePrice(t *testing.T) {
	tests := []struct {
		text, currency string
		minor          int64
		want           string
	}{
		{"1.234,50 kr.", "", 123450, "DKK"},
		{"1.234", "", 123400, "DKK"},
		{"1,234", "", 123400, "DKK"},
		{"351,-", "", 35100, "DKK"},
		{"351.-", "", 35100, "DKK"},
		{"4.999,-", "", 499900, "DKK"},
		{"351,00,-", "", 35100, "DKK"},
		{"1,234.50", "", 123450, "DKK"},
		{"1.234.567,89", "", 123456789, "DKK"},
		{"1,234,567.89", "", 123456789, "DKK"},
		{"1.234.567", "", 123456700, "DKK"},
		{"1 234,50 kr", "", 123450, "DKK"},
		{"1\u00a0234,50\u00a0kr", "", 123450, "DKK"},
		{"1\u202f234 kr", "", 123400, "DKK"},
		{"1'234.50", "CHF", 123450, "CHF"},
		{"2843", "", 284300, "DKK"},
		{"2.843,00", "", 284300, "DKK"},
		{"16,99", "EUR", 1699, "EUR"},
		{"16.9", "EUR", 1690, "EUR"},
		{"0,125", "", 13, "DKK"},
		{"0,00", "", 0, "DKK"},
		{"1234,5678", "", 123457, "DKK"},
		{"1234.567", "", 123457, "DKK"},
		{"kr. 39", "", 3900, "DKK"},
		{"kr 39", "SEK", 3900, "SEK"},
		{"DKK 351.00", "EUR", 35100, "DKK"},
		{"€16.99", "", 1699, "EUR"},
		{"16,99 €", "DKK", 1699, "EUR"},
		{"$1,299.99", "", 129999, "USD"},
		{"£5", "", 500, "GBP"},
		{"JPY 1,234", "", 1234, "JPY"},
		{"Pris: 351,00 kr. inkl. moms", "", 35100, "DKK"},
	}
	for _, tt := range tests {
		got, err := ParsePrice(tt.text, tt.currency)
		if err != nil || got != (shop.Money{Minor: tt.minor, Currency: tt.want}) {
			t.Errorf("ParsePrice(%q, %q) = %v, %v, want %d %s", tt.text, tt.currency, got, err, tt.minor, tt.want)
		}
	}
	for _, text := range []string{"", "gratis", "-", "Før 399,- Nu 299,-", "2 x 39,00", "-351", "- 351,00", "1.23.4", "1.2345.678,00", "12 34", "1 2345", "99999999999999999999"} {
		if got, err := ParsePrice(text, ""); !errors.Is(err, ErrNoPrice) {
			t.Errorf("ParsePrice(%q) = %v, %v, want ErrNoPrice", text, got, err)
		}
	}
}

func TestParseDecimal(t *testing.T) {
	tests := []struct {
		text, currency string
		minor          int64
	}{
		{"351", "DKK", 35100},
		{"351.00", "DKK", 35100},
		{"9495.0", "DKK", 949500},
		{" 16.99 ", "EUR", 1699},
		{"16.990000000000002", "EUR", 1699},
		{"16.985", "EUR", 1699},
		{"16.984999", "EUR", 1698},
		{"0.999", "EUR", 100},
		{"1.234", "DKK", 123},
		{"1234", "JPY", 1234},
		{"1.5", "KWD", 1500},
	}
	for _, tt := range tests {
		got, err := ParseDecimal(tt.text, tt.currency)
		if err != nil || got != (shop.Money{Minor: tt.minor, Currency: tt.currency}) {
			t.Errorf("ParseDecimal(%q, %s) = %v, %v, want %d", tt.text, tt.currency, got, err, tt.minor)
		}
	}
	for _, text := range []string{"", "351,00", "-1", "1e3", "1e999999999", ".5", "1.", "12345678901234567890"} {
		if got, err := ParseDecimal(text, "DKK"); !errors.Is(err, ErrNoPrice) {
			t.Errorf("ParseDecimal(%q) = %v, %v, want ErrNoPrice", text, got, err)
		}
	}
}

func TestParseStock(t *testing.T) {
	for text, want := range map[string]shop.Stock{
		"http://schema.org/InStock":              shop.StockIn,
		"https://schema.org/InStock/":            shop.StockIn,
		"schema:InStock":                         shop.StockIn,
		"InStock":                                shop.StockIn,
		"in stock":                               shop.StockIn,
		"in_stock":                               shop.StockIn,
		"https://schema.org/LimitedAvailability": shop.StockIn,
		"https://schema.org/OutOfStock":          shop.StockOut,
		"out of stock":                           shop.StockOut,
		"https://schema.org/PreOrder":            shop.StockOut,
		"https://schema.org/BackOrder":           shop.StockOut,
		"https://schema.org/InStoreOnly":         shop.StockOut,
		"https://schema.org/Discontinued":        shop.StockOut,
		"På lager":                               shop.StockIn,
		"Mere end 10 på lager":                   shop.StockIn,
		"10 stk. på lager":                       shop.StockIn,
		"0 stk. på lager":                        shop.StockOut,
		"Ikke på lager":                          shop.StockOut,
		"Udsolgt":                                shop.StockOut,
		"":                                       shop.StockUnknown,
		"https://schema.org/MadeToOrder":         shop.StockUnknown,
		"Ring for info":                          shop.StockUnknown,
	} {
		if got := ParseStock(text); got != want {
			t.Errorf("ParseStock(%q) = %s, want %s", text, got, want)
		}
	}
}
