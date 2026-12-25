# Architecture

How the code is put together, and the decisions made where the spec left room.
`docs/spec.md` says what the app must do and wins over this file.

## Packages

| Path | Job |
| --- | --- |
| `cmd/shopcom` | `serve` (default), `healthcheck`. Wiring only. |
| `internal/shop` | Shared types: `Product`, `Money`, `Query`, `Connector`, `Searcher`, `Registry`. No I/O. |
| `internal/fetch` | The only way out to the internet for shop pages, images and rates. Refuses home-network addresses, paces each host, honours `Retry-After`, caps size and redirects. |
| `internal/extract` | Shared page parsing: JSON-LD, microdata, OpenGraph, Danish number formats. |
| `internal/shop/<id>` | One connector per shop: `proshop`, `power`, `computersalg`, `avcables`, `bambulab`, `aliexpress`, `farnell`, `generic`. |
| `internal/match` | Compares two products: same, suggestion, or no match, with the reason. |
| `internal/currency` | Daily exchange rates to DKK. |
| `internal/plan` | The buying plan: exact minimum total. Pure functions. |
| `internal/store` | SQLite: schema, migrations, queries. |
| `internal/auth` | Password hash, sessions, attempt limits, Cloudflare Access proof. |
| `internal/app` | Use cases: add, match, refresh, plan, purchase, undo. Background jobs. |
| `internal/api` | HTTP JSON API and the embedded web app. |
| `web` | React and TypeScript app, embedded with `-tags webdist`. |
| `e2e` | Playwright tests against the real binary with fake shops. |

## Rules

- Money is an integer in minor units plus a currency. Never floats. Prices shown
  to Marc include Danish VAT and are in DKK; the original is kept.
- Unit tests never touch the internet. Fixtures are small, trimmed to the parts the
  parser reads, and hold no cookies, tokens, IP addresses or session IDs. Tests
  against the real shops are behind the build tag `live` and are never run in CI.
- Requests to shops use an honest, generic User-Agent and no evasion.
  They never carry Marc's name, email or the repo address.
- The repo is public: no secrets, and nothing about the home network.

## Decisions

- **Quantity stays together.** All units of one item are bought at one shop.
- **Priority** is `now` or `later`. An item is `active` or `purchased`.
- **Groups.** `compare` items take part in the plan. `bambulab` and `aliexpress`
  items form their own groups with their own totals.
- **Offers** belong to an item: one per shop, URL and variant. State is
  `accepted`, `suggested` or `rejected`. Only accepted offers are used in a plan.
  Rejected answers are remembered, so the offer is not suggested again.
- **Manual prices** carry their date and are never overwritten by a refresh. If a
  refresh finds a different price, it is kept beside it and Marc is asked.
- **Estimates.** A price not confirmed within 48 hours is marked as an estimate.
  Shipping is marked when it is:
  - the 50 kr. used when nothing is known
  - from product pages, if a product in the order does not state it or has a price
    that is itself an estimate
  - from a shop's own rule that is `Unconfirmed`, meaning it was not read from the
    shop itself, as for Bambu Lab, until Marc edits the rule

  Shipping from any other rule, or stated by every product in the order and read
  within 48 hours, is not marked.
- **First password** comes from `SHOPCOM_INITIAL_PASSWORD`, used only while the
  database has none. After that it is changed in Settings.
- **Cloudflare Access** is required by default: the server refuses to start without
  `SHOPCOM_ACCESS_TEAM_DOMAIN` and `SHOPCOM_ACCESS_AUD`, unless
  `SHOPCOM_ACCESS_DISABLED=true` is set for local use.
