#!/bin/sh
# Runs the real server with built-in fake shops, offline, on http://localhost:8098.
#
#   scripts/dev.sh           with a list of products to look at
#   scripts/dev.sh --empty   with an empty list
#   scripts/dev.sh --app     also builds the web app and serves it. Without this, run
#                            `npm run dev` in web, which forwards /api to this server.
#
# The password is "shopcom-dev-password". All data is thrown away at the end.
# SHOPCOM_PORT changes the port.
set -eu
cd "$(dirname "$0")/.."

seed=yes
tags=e2e
for argument in "$@"; do
	case "$argument" in
	--empty) seed=no ;;
	--app) tags=e2e,webdist ;;
	*)
		sed -n '2,10s/^# \{0,1\}//p' "$0"
		exit 2
		;;
	esac
done

export SHOPCOM_PORT="${SHOPCOM_PORT:-8098}"
export SHOPCOM_HOST=127.0.0.1
export SHOPCOM_ACCESS_DISABLED=true
export SHOPCOM_PLAIN_HTTP=true
export SHOPCOM_INITIAL_PASSWORD=shopcom-dev-password
unset SHOPCOM_ACCESS_TEAM_DOMAIN SHOPCOM_ACCESS_AUD

work=$(mktemp -d)
export SHOPCOM_DATA="$work/data"
server=
cleanup() {
	trap - EXIT INT TERM
	if [ -n "$server" ]; then
		kill "$server" 2>/dev/null || true
		wait "$server" 2>/dev/null || true
	fi
	rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ "$tags" != e2e ]; then
	(cd web && npm run build)
fi
go build -tags "$tags" -o "$work/shopcom" ./cmd/shopcom
"$work/shopcom" &
server=$!

url="http://127.0.0.1:$SHOPCOM_PORT/api"
tries=0
until "$work/shopcom" healthcheck 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -gt 100 ] || ! kill -0 "$server" 2>/dev/null; then
		echo "The server did not start." >&2
		exit 1
	fi
	sleep 0.1
done

if [ "$seed" = yes ]; then
	send() {
		curl --silent --show-error --fail --output /dev/null --cookie "$work/cookies" --cookie-jar "$work/cookies" \
			--header 'X-Shopcom: 1' --header 'Sec-Fetch-Site: same-origin' --header 'Content-Type: application/json' \
			--request "$1" --data "$3" "$url$2"
	}
	post() { send POST "$@"; }
	patch() { send PATCH "$@"; }
	post /session "{\"password\":\"$SHOPCOM_INITIAL_PASSWORD\"}"
	post /items '{"url":"https://www.let-elektronik.dk/shop/bme280","priority":"later"}'
	post /items '{"url":"https://www.aliexpress.com/item/1005009244465273.html"}'
	post /items '{"url":"https://eu.store.bambulab.com/products/pla-basic-filament"}'
	post /items '{"url":"https://www.proshop.dk/Raspberry-Pi/Raspberry-Pi-5-16GB/3322840"}'
	post /items '{"url":"https://www.av-cables.dk/products/usb-c-kabel-2m"}'
	post /items '{"url":"https://www.proshop.dk/Mus/Logitech-MX-Master-3S/3080911","priority":"later"}'
	post /items '{"url":"https://dk.farnell.com/mean-well/uhp-350-24/power-supply/dp/3002717"}'
	post /items '{"url":"https://www.csmegastore.dk/i/9150907/ironwolf-8tb","quantity":2}'
	post /items '{"url":"https://www.power.dk/smart-home/tp-link-tapo-p110/p-1580321/"}'
	post /items '{"url":"https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance/2773177"}'

	# Items have the numbers 1 to 10, in this order.
	post /projects '{"name":"Home server"}'
	post /projects '{"name":"3D printer"}'
	patch /items/3 '{"projectId":2}'
	patch /items/7 '{"projectId":2,"buyer":"company"}'
	patch /items/8 '{"projectId":1,"buyer":"company"}'
	patch /items/10 '{"projectId":1}'

	# The fake reader of mails knows the fields in internal/app/fakeshops/mail.go.
	send PUT /keys/anthropic '{"value":"any-key-will-do"}'
	token=$(curl --silent --show-error --fail --cookie "$work/cookies" --header 'X-Shopcom: 1' --header 'Sec-Fetch-Site: same-origin' \
		--request POST "$url/tokens/mail" | sed 's/.*"token":"\([^"]*\)".*/\1/')
	mail() {
		printf 'From: %s\nSubject: %s\n\n%s\n' "$1" "$2" "$3" | curl --silent --show-error --fail --output /dev/null \
			--header "Authorization: Bearer $token" --header 'Content-Type: message/rfc822' --data-binary @- "$url/mail"
	}
	tomorrow=$(date -d tomorrow +%F 2>/dev/null || date -v+1d +%F)
	mail 'Computersalg <ordre@computersalg.example>' 'We confirm your order' "Shop: Computersalg
Order number: 4410882
Contents: Seagate IronWolf 8TB, 2 pieces
News: The order was confirmed."
	mail 'GLS <noreply@gls.example>' 'Your parcel is on its way' "Shop: Computersalg
Order number: 4410882
Carrier: GLS
Tracking number: 90211 4458 731
Place: Taulov
Expected: $tomorrow
News: GLS has the parcel.
Follow it at https://gls.example/track/902114458731"
	mail 'PostNord <info@postnord.example>' 'Your parcel is ready' "Shop: AliExpress
Contents: Camera module
Carrier: PostNord
Tracking number: 00370 7300 1122
Pick up at: Super Kiosk, Main Street 4
Code: 7788
Before: $tomorrow
News: The parcel waits in the parcel shop."
	mail 'Proshop <news@proshop.example>' 'Winter sale' 'Up to half off all keyboards.'
fi

echo "Shopcom with fake shops: http://localhost:$SHOPCOM_PORT  password: $SHOPCOM_INITIAL_PASSWORD" >&2
wait "$server"
