# Shopcom

Remembers what Marc needs to buy and finds the cheapest way to order it. A Go server with
an embedded React app, SQLite, one container.

`CLAUDE.md` is a symlink to this file. Keep it one.

## Read first

- [docs/spec.md](docs/spec.md) says what the app must do, and wins over everything else.
- [docs/architecture.md](docs/architecture.md) has the packages, the rules for code, and every
  decision made where the spec left room. Record a new decision there, in the same change.
- [docs/api.md](docs/api.md) is the contract between `internal/api` and `web`. Change both
  sides and the file together.

## Check

`scripts/check.sh` is exactly what CI runs. Run the parts you touched before you push:
`go`, `web`, `e2e`, `image`, `repo`.

- `scripts/dev.sh --app` starts the real server with fake shops, for looking at a change.
- The browser tests use the products in `internal/app/fakeshops`. A changed price or shop
  there changes the totals in `e2e/tests`.
- `e2e` finds things by role and name. Leave exact sentences out of the tests, so that
  wording can change freely.
- `npm ci` empties `node_modules`. If other agents share your checkout, run `web` and `e2e`
  from a worktree.

## This repository is public

- Everything in it can be read by anyone: code, fixtures, commit messages, CI logs. Keep out
  secrets, personal details, and anything about the home network, such as addresses, host
  names and how it is deployed. That lives in a private repository.
- Trim saved shop pages to what the parser reads.
- Workflows run code from strangers' pull requests. The rules are at the top of
  [ci.yml](.github/workflows/ci.yml).

## Real shops

CI and ordinary tests never contact a shop. Tests that do have the build tag `live`: run them
by hand, for one shop, only when its connector changes, as
[internal/shop/livetest/doc.go](internal/shop/livetest/doc.go) describes. When a shop blocks
you, stop and tell Marc.
