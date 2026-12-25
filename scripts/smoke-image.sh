#!/usr/bin/env bash
# Starts a Shopcom image the way it runs at home, locked down, and checks what can only
# be seen from outside: that it refuses unsafe settings, runs without rights, and keeps
# its data when the container is replaced.
#
#   scripts/smoke-image.sh IMAGE [REVISION]
#
# The image has the real shops in it, so its network has no way out: nothing here can
# reach them. Needs Docker on Linux, curl and jq. Everything it makes is removed again.
set -euo pipefail

image=${1:?usage: scripts/smoke-image.sh IMAGE [REVISION]}
revision=${2:-}
name=shopcom-smoke-$$
password=only-for-this-smoke-test
work=$(mktemp -d)

cleanup() {
	docker rm --force --volumes "$name" >/dev/null 2>&1 || true
	docker volume rm --force "$name" >/dev/null 2>&1 || true
	docker network rm "$name" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

ok() { echo "ok    $*"; }
fail() {
	echo "FAIL  $*" >&2
	docker logs "$name" >&2 2>/dev/null || true
	exit 1
}
same() { # what, expected, actual
	[ "$2" = "$3" ] || fail "$1: expected \"$2\", got \"$3\""
	ok "$1: $3"
}

locked=(--read-only --cap-drop ALL --security-opt no-new-privileges)

# refuses WHAT TEXT [docker options]: the server ends by itself, with an error that has
# TEXT in it. A server that starts anyway is stopped after a while and fails the check.
refuses() {
	local what=$1 text=$2 code=0
	shift 2
	timeout --kill-after=5 20 docker run --rm --name "$name" --network none "${locked[@]}" --tmpfs /data:uid=99,gid=100 \
		"$@" "$image" >"$work/refused" 2>&1 || code=$?
	docker rm --force "$name" >/dev/null 2>&1 || true
	if [ "$code" != 1 ] || ! grep -q -- "$text" "$work/refused"; then
		cat "$work/refused" >&2
		fail "$what: exit code $code, and the message should name $text"
	fi
	ok "$what"
}

refuses "refuses to start without Cloudflare Access" SHOPCOM_ACCESS_TEAM_DOMAIN \
	-e SHOPCOM_INITIAL_PASSWORD="$password"
refuses "refuses to start with half of the Access settings" SHOPCOM_ACCESS_AUD \
	-e SHOPCOM_INITIAL_PASSWORD="$password" -e SHOPCOM_ACCESS_TEAM_DOMAIN=example.cloudflareaccess.com
refuses "refuses to start without a first password" SHOPCOM_INITIAL_PASSWORD \
	-e SHOPCOM_ACCESS_DISABLED=true

# The fake shops of the browser tests (build tag e2e) must not be in what ships. The e2e
# part of scripts/check.sh proves that this name does show up in a build that has them.
docker create --name "$name" "$image" >/dev/null
docker cp --quiet "$name:/usr/local/bin/shopcom" "$work/shopcom"
docker rm --volumes "$name" >/dev/null
if grep -q internal/app/fakeshops "$work/shopcom"; then fail "the image contains the fake shops"; fi
ok "no fake shops inside"

docker network create --internal "$name" >/dev/null
docker volume create "$name" >/dev/null

# start [docker options]: runs the server on the same data, and waits until Docker calls
# it healthy, which also proves the image's own health check.
start() {
	docker run --detach --name "$name" --network "$name" "${locked[@]}" --volume "$name:/data" "$@" "$image" >/dev/null
	local health=
	for _ in $(seq 60); do
		health=$(docker inspect --format '{{.State.Status}} {{.State.Health.Status}}' "$name")
		case $health in
		"running healthy") break ;;
		running*) sleep 0.5 ;;
		*) break ;;
		esac
	done
	[ "$health" = "running healthy" ] || fail "the container is not healthy: $health"
	url=http://$(docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$name"):8080/api
}
stop() {
	docker stop --time 15 "$name" >/dev/null
	same "stops cleanly, exit code" 0 "$(docker inspect --format '{{.State.ExitCode}}' "$name")"
	docker rm "$name" >/dev/null
}
# call METHOD PATH [BODY]: prints the status. The answer is in $work/answer.
call() {
	curl --silent --show-error --max-time 20 --request "$1" --output "$work/answer" --write-out '%{http_code}' \
		--cookie "$work/cookies" --cookie-jar "$work/cookies" \
		--header 'X-Shopcom: 1' --header 'Sec-Fetch-Site: same-origin' --header 'Content-Type: application/json' \
		${3:+--data "$3"} "$url$2"
}
signin() { call POST /session "{\"password\":\"$password\"}"; }

start -e SHOPCOM_ACCESS_DISABLED=true -e SHOPCOM_PLAIN_HTTP=true -e SHOPCOM_INITIAL_PASSWORD="$password"
ok "starts locked down and becomes healthy"
if [ -n "$revision" ]; then
	call GET /health >/dev/null
	same "revision" "$revision" "$(jq -r .revision "$work/answer")"
fi

status=/proc/$(docker inspect --format '{{.State.Pid}}' "$name")/status
same "user and group" "99 100" "$(awk '/^Uid:/ {u=$2} /^Gid:/ {g=$2} END {print u, g}' "$status")"
same "capabilities" 0000000000000000 "$(awk '/^CapEff:/ {print $2}' "$status")"
same "no new privileges" 1 "$(awk '/^NoNewPrivs:/ {print $2}' "$status")"

same "list without a login" 401 "$(call GET /items)"
same "login" 200 "$(signin)"
same "adding an item" 201 "$(call POST /items '{"name":"Smoke test lamp","shopName":"Corner shop","priceDkk":12345}')"
same "the web app" 200 "$(curl --silent --output "$work/page" --write-out '%{http_code}' "${url%/api}/")"
grep -q '/assets/' "$work/page" || fail "the page is not the built web app"
ok "the built web app is inside"
stop

# A new container on the same data, now without the first password.
start -e SHOPCOM_ACCESS_DISABLED=true -e SHOPCOM_PLAIN_HTTP=true
rm -f "$work/cookies"
same "login after a restart" 200 "$(signin)"
same "reading the list after a restart" 200 "$(call GET /items)"
same "the item after a restart" "Smoke test lamp 12345" "$(jq -r '.items[] | "\(.name) \(.best.priceDkk)"' "$work/answer")"
stop

# With Cloudflare Access on, as it runs at home. Healthy without a proof, but nothing else is.
start -e SHOPCOM_ACCESS_TEAM_DOMAIN=example.cloudflareaccess.com -e SHOPCOM_ACCESS_AUD=smoke-test
same "login without a proof from Cloudflare Access" 403 "$(signin)"
same "page without a proof from Cloudflare Access" 403 "$(curl --silent --output /dev/null --write-out '%{http_code}' "${url%/api}/")"
stop

echo "The image works."
