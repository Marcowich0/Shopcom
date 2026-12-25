#!/usr/bin/env bash
# Everything CI checks, so that it can be run before a push. CI runs these same parts, one
# in each job (.github/workflows/ci.yml).
#
#   scripts/check.sh            all parts
#   scripts/check.sh go         format, vet, tests with the race detector, vulnerabilities
#   scripts/check.sh web        lint, types, unit tests, build, npm advisories
#   scripts/check.sh e2e        browser tests against the real server with fake shops.
#                               More arguments go to Playwright, such as `-g history`
#   scripts/check.sh image      builds the Docker image and tries it out
#   scripts/check.sh repo       looks for secrets in every commit, and lints the workflows
#
# Needs Go, Node and npm; image and repo need Docker. No part contacts a shop.
set -euo pipefail
cd "$(dirname "$0")/.."

# Dependabot does not see these three. Look for new versions now and then.
govulncheck=golang.org/x/vuln/cmd/govulncheck@v1.11.0
gitleaks=ghcr.io/gitleaks/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f
actionlint=rhysd/actionlint:1.7.12@sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667

say() { printf '\n== %s\n' "$*"; }

check_go() {
	say "Format"
	local unformatted
	unformatted=$(gofmt -l cmd internal web/*.go)
	if [ -n "$unformatted" ]; then
		printf 'Run gofmt -w on:\n%s\n' "$unformatted" >&2
		return 1
	fi
	go mod tidy -diff

	say "Vet, for every kind of build"
	# The tag webdist embeds web/dist. Its content doesn't matter here.
	if [ ! -e web/dist/index.html ]; then
		mkdir -p web/dist
		cp web/stub/index.html web/dist/
	fi
	local tags
	for tags in "" webdist e2e live; do go vet -tags "$tags" ./...; done

	say "Tests, with the race detector"
	go test -race -short ./...
	go test -race -short -tags e2e ./internal/app/fakeshops
	say "Buying plan against brute force, in full"
	go test ./internal/plan

	say "Known vulnerabilities in code that is called"
	go run "$govulncheck" -tags webdist ./...
}

check_web() {
	(
		cd web
		say "Packages"
		npm ci --ignore-scripts --no-audit --no-fund
		say "Lint, types and unit tests"
		npm run lint
		npm run typecheck
		npm test
		say "Build"
		npm run build
		say "Advisories, high and critical"
		npm audit --audit-level=high
	)
	(cd e2e && npm audit --audit-level=high)
}

check_e2e() {
	say "Web app and server with fake shops"
	(cd web && npm ci --ignore-scripts --no-audit --no-fund && npm run build)
	local work code=0
	work=$(mktemp -d)
	go build -trimpath -ldflags="-s -w" -tags e2e,webdist -o "$work/shopcom" ./cmd/shopcom
	# scripts/smoke-image.sh looks for this name to prove that the image has no fake shops.
	if ! grep -q internal/app/fakeshops "$work/shopcom"; then
		echo "A build with the fake shops doesn't show it, so the check in scripts/smoke-image.sh proves nothing." >&2
		rm -rf "$work"
		return 1
	fi

	say "Browser tests"
	(
		cd e2e
		npm ci --ignore-scripts --no-audit --no-fund
		npm run typecheck
		# Only CI may install system packages.
		npx playwright install --only-shell ${CI:+--with-deps} chromium
		SHOPCOM_E2E_BINARY="$work/shopcom" npx playwright test "$@"
	) || code=$?
	rm -rf "$work"
	return "$code"
}

# The image is left behind as shopcom:check, for CI to publish.
check_image() {
	say "Image"
	local revision
	revision=$(git rev-parse HEAD)
	docker build --platform linux/amd64 --provenance=false --build-arg REVISION="$revision" --tag shopcom:check .
	say "Trying it out"
	scripts/smoke-image.sh shopcom:check "$revision"
}

check_repo() {
	# At the same paths inside, so that it also works from a Git worktree.
	local git_dir
	git_dir=$(git rev-parse --path-format=absolute --git-common-dir)
	local in_repo=(docker run --rm --network none --user "$(id -u):$(id -g)"
		--volume "$PWD:$PWD:ro" --volume "$git_dir:$git_dir:ro" --workdir "$PWD")
	say "Secrets, in every commit"
	"${in_repo[@]}" "$gitleaks" git --redact --no-banner .
	say "Workflows"
	"${in_repo[@]}" "$actionlint" -color
}

part=${1:-all}
[ $# -eq 0 ] || shift
case $part in
go) check_go ;;
web) check_web ;;
e2e) check_e2e "$@" ;;
image) check_image ;;
repo) check_repo ;;
all)
	check_go
	check_web
	check_e2e
	check_image
	check_repo
	;;
*)
	sed -n '2,14s/^# \{0,1\}//p' "$0"
	exit 2
	;;
esac
printf '\nAll fine: %s\n' "$part"
