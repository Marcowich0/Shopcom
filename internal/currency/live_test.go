//go:build live

package currency

import (
	"context"
	"testing"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

func TestLiveFeed(t *testing.T) {
	r, err := Fetch(context.Background(), fetch.New(fetch.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	dkk, err := r.ToDKK(shop.Money{Minor: 10000, Currency: "EUR"})
	// The krone is pegged to the euro at 7.46 ± 2.25 %.
	if err != nil || dkk.Minor < 72000 || dkk.Minor > 77000 {
		t.Errorf("100 EUR = %v, %v", dkk, err)
	}
	t.Logf("%s: %d rates, 100 EUR = %d øre", r.Date, len(r.PerEUR), dkk.Minor)
}
