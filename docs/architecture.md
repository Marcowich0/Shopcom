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
| `internal/mail` | Turns a mail as it was sent into plain text and a list of links. No I/O. |
| `internal/parcel` | Shared types for parcels, and `Reader`, which says what a mail tells about them. |
| `internal/parcel/claude` | The `Reader` that asks Claude. The only package that knows Anthropic's API. |
| `internal/store` | SQLite: schema, migrations, queries. |
| `internal/auth` | Password hash, signing in with Google, sessions, attempt limits, tokens for programs, Cloudflare Access proof. |
| `internal/app` | Use cases: add, match, refresh, plan, purchase, undo, share, parcels. Background jobs. |
| `internal/mcpserver` | The MCP server for agents: use cases of `internal/app` as tools. |
| `internal/api` | HTTP JSON API, the embedded web app, and the door to the MCP server. |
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
- **Buyer and project** are fields of an item, and a purchase reads them from its items.
  Correcting the history therefore changes the item, and undo keeps both. A new item is
  personal and has no project. Shopcom never guesses either.
- **One plan per buyer.** Personal and company items are planned as if they were two lists,
  so shipping, free-shipping limits and quantity discounts are never shared. Company prices
  include VAT too. A project never changes the plan.
- **Shipping belongs to no project.** One order can be for several, so the overview counts
  items by project and shows all shipping as one amount.
- **The same product twice** is two items, made with "Add again" and never by pasting a link
  once more. A copy gets the offers, price history and answers of the first, and from then
  on each has its own answers. A page that several items show is read once per refresh. In
  the plan, items for the same product and buyer count as one, so that they reach a quantity
  discount together and are ordered at one shop; each still has its own line.
- **Subtotals in the list** are best price times quantity, before shipping, and say how many
  items have no price. The buying plan can come out differently, since it sometimes pays more
  for an item to save on shipping. While nothing has a project, the list is not divided.
- **Deleting a project** leaves its items and purchases without one.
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
  - from product pages, if a product in the order does not state it, has a price
    that is itself an estimate, or states only the shop's cheapest delivery
  - from a shop's own rule that is `Unconfirmed`, meaning it was not read from the
    shop itself, as for Bambu Lab, until Marc edits the rule

  Shipping from any other rule, or stated by every product in the order and read
  within 48 hours, is not marked.
- **Shops' own shipping rules** are left out for products they do not cover, such as
  Bambu Lab's printers. Marc's own rule always counts.
- **Used goods** are never accepted by themselves; their name starts with "Used:".
- **Learned codes.** An item can learn a barcode, part number or brand from an accepted
  offer. When Marc corrects a code or rejects that offer, everything learned is dropped
  and the other offers are judged again.
- **A page that changes product** never carries its offer along. An offer Shopcom found
  is removed; one Marc added keeps its old price and counts as out of stock.
- **Quantity discounts** count at the item's quantity. In the Bambu Lab group, all
  variants of one product that are bought now count together.
- **Bambu Lab lists German VAT.** Prices are converted to Danish VAT, as its FAQ says
  the order will be, and the listed price is shown beside them. No Danish checkout has
  been seen.
- **AliExpress prices are typed by hand.** In the one browser test the price did appear,
  but for a preselected 3-pack, and a browser would add several hundred MB of memory.
- **AV-Cables needs an agent profile** at a neutral public address
  (`SHOPCOM_UCP_PROFILE_URL`); `docs/agent-profile.json` can be hosted as it is. Without
  it the shop is not searched. The address is sent to the shop, so GitHub is refused.
- **What was bought is what was shown.** A purchase carries the prices, quantities and
  shipping on the screen, and is refused if the plan has changed since.
- **A shared order is a copy**, made from what is on the screen and refused if the plan has
  changed since, like a purchase. It knows nothing of the item it came from, so buying,
  changing or deleting that does not touch it. Sharing the same order again gives the same
  link, with 30 new days.
- **Nothing in a shared order is made for one shop.** The person who buys gets product links
  and quantities. Links that fill a basket exist at few shops, and each is different.
- **The link is the key to a shared order:** 130 random bits, never written to the log. The
  answer has fields of its own (`SharedOrder`), so nothing about the list gets into it by
  accident, and its pictures are asked for by their place in the order, so that they do not
  lead to others. Expired, stopped and made-up links all give the same answer.
- **The page of a shared order** is part of the web app, but starts without the session, the
  service worker and the data kept on the device.
- **First password** comes from `SHOPCOM_INITIAL_PASSWORD`, used only while the
  database has none. After that it is changed in Settings.
- **Google replaces the password** when its three settings are there, so that there is one way
  in. The stored password is kept: without the settings it works again, should Google ever
  refuse. Sessions that exist when the login or the account is changed stay valid.
- **The page of Google** is reached by redirects from the server, so the web app needs no script
  from Google. State, PKCE verifier and the page to return to are in a cookie for ten minutes.
  The ID token comes straight from Google over https, so its signature is not checked. Its
  audience, issuer, end and verified address are.
- **The address registered at Google** is made from the host of the request. Google refuses any
  other than the registered one, so it needs no setting.
- **Cloudflare Access** is on unless it is switched off on purpose: the server refuses to
  start without `SHOPCOM_ACCESS_TEAM_DOMAIN` and `SHOPCOM_ACCESS_AUD`, unless
  `SHOPCOM_ACCESS_DISABLED=true` is set.
- **Who is guessing passwords** is known by the visitor's address. Behind a proxy that is in
  a header, which anyone can write, so it is only believed next to a proof from Access, or
  if `SHOPCOM_CLIENT_IP_HEADER` names it. Without that, everyone counts as one visitor, and
  a stranger who guesses makes Marc wait too, for up to an hour.
- **Mails are pushed to Shopcom,** not fetched from a mailbox: it needs no password to the
  mailbox, and only sees what is forwarded. Anything that can send a request can hand them over.
- **One question to the model per mail,** and not an agent with tools. The model gets the mail,
  the parcels that are followed and the recent purchases, and fills in a form. A mail is written
  by a stranger, so nothing it says can make the model do anything; at worst the form is wrong.
- **The form is checked.** A parcel or purchase must be one that the model was told about. Order
  numbers, tracking numbers and pickup codes must be in the mail, links are chosen by their number
  in the mail, and days must be close to the date of the mail.
- **Which parcel a mail is about** is settled by the tracking number, then by the model, then by
  the order number. A second tracking number in an order is a second parcel.
- **Older mails never undo newer ones.** They fill in what is missing, since mails can arrive in
  the wrong order.
- **A removed parcel comes back** if there is a new mail about it.
- **Mails cost money,** so at most 200 in 24 hours are accepted, the same mail counts once, and
  one that gets no answer is tried six times. They are deleted after 14 days; the parcels stay.
- **A token for each kind of program,** and only its hash is stored. The one for mails lies at a
  mail service, so it opens nothing else.
- **Agents get no way to delete, buy or share,** since they also read web pages and mails written
  by others. Tracking links are left out of what they see for the same reason.
