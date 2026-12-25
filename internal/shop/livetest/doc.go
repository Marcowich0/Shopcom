// Package livetest tests the connectors against the real shops with the products in the
// spec. It only has tests, behind the build tag live:
//
//	go test -tags live -v ./internal/shop/livetest
//
// It makes some 40 requests, spaced like in the app. Prices and stock are logged and not
// checked, since they change. The AV-Cables tests need the address of an agent profile
// in SHOPCOM_UCP_PROFILE_URL and are skipped without it.
package livetest
