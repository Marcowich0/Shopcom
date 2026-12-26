# HTTP API

JSON over HTTP, used only by the web app. All paths start with `/api`. Everything
except `GET /api/health`, `GET /api/session`, `POST /api/session` and what is under
`/api/shared/` needs a login.

- Amounts in DKK are integers in øre, in fields ending in `Dkk`. An original price is
  `{ "minor": 1999, "currency": "EUR" }`. Times are RFC 3339 in UTC.
- Missing values are `null`, never left out. Lists are never `null`.
- Errors: a fitting status and `{ "error": { "code": "blocked", "message": "…" } }`.
  The message is plain English that can be shown as it is.
  Codes: `invalid`, `unauthorized`, `rate_limited`, `not_found`, `conflict`,
  `blocked`, `not_product`, `needs_key`, `unreachable`, `internal`.
  Trouble at a shop (`blocked`, `not_product`, `needs_key`, `unreachable`) has status
  422, because Cloudflare replaces a 502 with its own page.
- Requests that change something need the header `X-Shopcom: 1` and a same-origin
  `Origin` or `Sec-Fetch-Site`, and get 403 without them. Bodies are JSON of at most
  64 KB with only the fields listed here; an unknown field is an error.
- Every request except `GET /health` must also carry a valid proof from Cloudflare
  Access, unless that is switched off. Without one, the server answers 403 itself. When
  the sign-in at Cloudflare has expired, Cloudflare answers instead, with a redirect to
  its own domain, and the page must be loaded again. The manifest is only fetched
  with cookies if its link has `crossorigin="use-credentials"`.
- The Content-Security-Policy allows only files from Shopcom itself: no inline scripts,
  no `<style>` tags, and no pictures from other addresses.

## Types

```ts
type Priority = 'now' | 'later'
type Group = 'compare' | 'bambulab' | 'aliexpress'
type Buyer = 'personal' | 'company'
type Stock = 'in_stock' | 'out_of_stock' | 'unknown'
type Money = { minor: number; currency: string }

type Shop = {
  id: string; name: string; group: Group
  readsLinks: boolean; searches: boolean; needsKey: boolean; hasKey: boolean
  shippingFeeDkk: number | null; freeShippingFromDkk: number | null   // the rule
  shippingRuleSource: 'user' | 'shop' | null
  lastError: string | null; retryAt: string | null
}
type Offer = {
  id: number; shopId: string; shopName: string
  url: string                                        // "" if Marc gave none
  name: string
  imageUrl: string | null; variant: string | null
  priceDkk: number | null; original: Money | null   // for one unit, with VAT
                                                    // original is null for a price in DKK
  vatAdded: boolean                                  // 25% was added by Shopcom
  manual: boolean; priceAt: string | null
  estimate: boolean                                  // price older than 48 hours
  foundPriceDkk: number | null                       // differs from a manual price; ask Marc
  stock: Stock; delivery: string | null
  shippingDkk: number | null                         // stated on the page or typed by Marc
  state: 'accepted' | 'suggested' | 'rejected'
  matchReason: string | null; ean: string | null; mpn: string | null
  checkedAt: string | null; error: string | null
}
type ProjectRef = { id: number; name: string }
type ItemSummary = {
  id: number; name: string; imageUrl: string | null; brand: string | null
  priority: Priority; quantity: number; group: Group
  best: { offerId: number; shopId: string; shopName: string; priceDkk: number
          stock: Stock; estimate: boolean; manual: boolean } | null
  offerCount: number; suggestionCount: number
  status: 'ready' | 'searching' | 'needs_variant' | 'needs_price'
  outOfStock: boolean            // out of stock at every shop
  createdAt: string
  project: ProjectRef | null; buyer: Buyer
}
type Item = ItemSummary & {
  ean: string | null; mpn: string | null; notes: string
  offers: Offer[]
  variants: { id: string; name: string; imageUrl: string | null; priceDkk: number | null; stock: Stock }[]
  history: { shopId: string; shopName: string; points: { at: string; priceDkk: number }[] }[]
  searchedShops: { shopId: string; shopName: string; result: 'found' | 'none' | 'error' | 'searching'; message: string | null }[]
}
```

## Endpoints

| Method and path | Body | Returns |
| --- | --- | --- |
| `GET /health` | | `{ ok, revision }` |
| `GET /session` | | `{ authenticated }` |
| `POST /session` | `{ password }` | `{ authenticated: true }`, or 401 / 429 with `Retry-After` |
| `DELETE /session` | | 204 |
| `POST /password` | `{ current, next }` | 204. Signs out other devices |
| `GET /items` | | `{ items: ItemSummary[], refresh: Refresh }` |
| `POST /items` | `{ url }` or `{ name, … }` as below | 201 `Item`. Adding a link already on the list returns 200 and the existing item |
| `GET /items/{id}` | | `Item` |
| `PATCH /items/{id}` | any of `name, brand, ean, mpn, imageUrl, quantity, priority, notes, projectId, buyer` | `Item` |
| `DELETE /items/{id}` | | 204 |
| `POST /items/{id}/copy` | | 201 `Item`. The same product as a separate item. See below |
| `POST /items/{id}/variant` | `{ variantId }` | `Item` |
| `POST /items/{id}/search` | | 202 `Item`. Searches the other shops again |
| `POST /items/{id}/refresh` | | 202 `Item` |
| `POST /items/{id}/offers` | `{ url }` or `{ shopId or shopName, url?, priceDkk, shippingDkk?, stock? }` | 201 `Item` |
| `PATCH /offers/{id}` | any of `state, priceDkk, shippingDkk, stock, useFoundPrice, automatic` | `Item`. See below |
| `DELETE /offers/{id}` | | `Item`. It is not suggested again |
| `POST /refresh` | | 202 `{ refresh: Refresh }`. Refreshes every item |
| `GET /plan` | | `Plan` |
| `POST /purchases` | `{ shopId, buyer, group, lines: [{ itemId, offerId }] }` | 201 `{ purchase: Purchase }`. The same order again, as from a double click, returns the same purchase. 409 if the list has changed |
| `GET /purchases` | | `{ purchases: Purchase[] }`, newest first |
| `PATCH /purchases/{id}` | `{ buyer?, lines?: [{ itemId, projectId }] }` | `{ purchase: Purchase }`. Corrects who bought it and what for. `projectId: null` is no project |
| `DELETE /purchases/{id}` | | 204. Undo: the items go back on the list |
| `POST /shares` | as `POST /purchases` | 201 `{ share: Share }`. The same order again returns the same link, which then lasts longer. 409 if the plan has changed |
| `GET /shares` | | `{ shares: Share[] }`, the links that work now, newest first |
| `DELETE /shares/{id}` | | 204. The link stops working |
| `GET /shared/{token}` | | `SharedOrder`, without a login. 404 if the link has expired, was stopped or never existed |
| `GET /shared/{token}/images/{line}` | | The picture of a line, counted from 0, without a login. Answers as `GET /images/{id}` does |
| `GET /projects` | | `Projects` |
| `POST /projects` | `{ name }` | 201 `ProjectRef`, or 200 with the one that has the name already, whatever its capital letters |
| `PATCH /projects/{id}` | `{ name }` | `ProjectRef`. 409 if another project has the name |
| `DELETE /projects/{id}` | | 204. Its items and purchases stay, without a project |
| `GET /settings` | | `{ shops: Shop[], keys: { farnell: { set: boolean, hint: string \| null } }, rates: { date: string \| null }, version: string }` |
| `PATCH /shops/{id}` | `{ shippingFeeDkk, freeShippingFromDkk }`, both null to clear the rule | `Shop` |
| `PUT /keys/{name}` | `{ value }` | 204. The key is never sent back |
| `DELETE /keys/{name}` | | 204 |
| `GET /images/{id}` | | The picture, stored by Shopcom |

`POST /items` by hand: `{ name, brand?, ean?, mpn?, url?, imageUrl?, shopId or shopName,
priceDkk?, shippingDkk?, quantity?, priority?, notes? }`. When a link gives only some
fields, or the shop blocks it, the item is still made with what was found (at least the
brand and MPN from a Farnell link) and has status `needs_price`. When nothing at all
was found, the error is returned and the web app offers the form for typing it in.
With a link, `quantity` and `priority` may be sent too. A link to a product that is on
the list through another shop adds that shop to the item, and returns 200.

`PATCH /items/{id}`: `null` clears `brand`, `ean`, `mpn`, `imageUrl` and `projectId`. A new `brand`,
`ean` or `mpn` starts a new search and judges the suggestions again, but never changes
what Marc has answered.

`POST /items/{id}/copy`: the copy knows the same offers, prices and answers, but starts like
any new item: Buy now, quantity 1, personal, no project and no notes. No shop is asked.

`PATCH /offers/{id}`:

- `state`: `accepted` or `rejected` is Marc's answer, which is remembered for that shop
  and link. `suggested` takes the answer back.
- `priceDkk` sets a manual price. `null` or `automatic: true` drops it.
- `useFoundPrice: true` replaces the manual price with `foundPriceDkk`. `false` keeps the
  manual price, and `foundPriceDkk` stays `null` until the shop's price changes again.
- `shippingDkk: null` drops the amount Marc typed.
- `stock` counts until the shop's page says something else.

`imageUrl` in answers is always `/api/images/{id}` or `null`, except in a `SharedOrder`. The picture is downloaded
the first time it is asked for, which can take some seconds. One that cannot be
downloaded gives 404, and `imageUrl` is `null` from then on. A picture never changes, so
it can be kept forever.

```ts
// Counts offers, for POST /refresh, POST /items/{id}/refresh and the daily refresh.
// lastAt is when everything was last checked.
type Refresh = { running: boolean; done: number; total: number; lastAt: string | null }

type PlanLine = {
  itemId: number; offerId: number; name: string; imageUrl: string | null; url: string
  quantity: number; unitDkk: number; totalDkk: number
  stock: Stock; delivery: string | null; estimate: boolean; manual: boolean; priceAt: string | null
}
type PlanOrder = {
  shopId: string; shopName: string; lines: PlanLine[]
  itemsDkk: number; shippingDkk: number; totalDkk: number
  shippingSource: 'rule' | 'page' | 'default'; shippingEstimate: boolean; estimate: boolean
  freeShippingRemainingDkk: number | null
}
type PlanGroup = {
  buyer: Buyer; group: Group; orders: PlanOrder[]
  itemsDkk: number; shippingDkk: number; totalDkk: number; estimate: boolean
  proven: boolean
  comparisons: { kind: 'cheapest_per_item' | 'single_shop'; shopName: string | null
                 totalDkk: number; orderCount: number; savingDkk: number }[]
  tips: { itemId: number; name: string; imageUrl: string | null; shopId: string; shopName: string
          savingDkk: number; extraDkk: number }[]
  unavailable: { itemId: number; name: string; imageUrl: string | null
                 reason: 'out_of_stock' | 'no_price' | 'needs_variant' }[]
}
// Personal first, and compare first for each buyer. The personal compare group is always
// there, the others only when there is something in them.
type Plan = { groups: PlanGroup[]; computedAt: string }

type Purchase = {
  id: number; shopId: string; shopName: string; buyer: Buyer; at: string
  lines: { itemId: number; project: ProjectRef | null; name: string; imageUrl: string | null; url: string | null; quantity: number; unitDkk: number; totalDkk: number }[]
  itemsDkk: number; shippingDkk: number; totalDkk: number; canUndo: boolean
}

// path is the page behind the link, such as "/o/<token>".
type Share = {
  id: number; path: string; shopName: string; lineCount: number; totalDkk: number
  createdAt: string; expiresAt: string
}
// Public to anyone with the link. A new field here is a decision to publish it.
type SharedOrder = {
  shopName: string
  lines: { name: string; variant: string | null; imageUrl: string | null; url: string | null
           quantity: number; unitDkk: number; totalDkk: number; estimate: boolean }[]
  itemsDkk: number; shippingDkk: number; shippingEstimate: boolean; totalDkk: number
  sharedAt: string; expiresAt: string
}

// All without shipping, which is only known for a whole order. `planned` is what is on the
// list, Later included, at its best price now. Items without a price are only counted.
type Split = { personalDkk: number; companyDkk: number }
type Costs = {
  spent: Split; planned: Split
  boughtCount: number; listCount: number; unpricedCount: number   // items, not pieces
}
type Projects = {
  projects: (ProjectRef & Costs)[]
  none: Costs               // what has no project
  shipping: Split           // paid for all purchases
}
```

## Settled after review

These extend the types above; server and web app both follow them.

- `variant: string | null` is also on `ItemSummary`, `PlanLine` and purchase lines, and
  is shown under the name wherever the item is named.
- `Offer.original` is always the price exactly as the shop lists it.
  `Offer.vat: 'included' | 'added' | 'converted'` says what Shopcom did to it:
  `converted` means another country's VAT was replaced by Danish VAT (Bambu Lab).
  `vatAdded` stays and equals `vat === 'added'`.
- `Offer.quantityPrices: { from: number; priceDkk: number }[]` holds the shop's
  quantity discounts (empty when none). `best.priceDkk` and `PlanLine.unitDkk` are the unit
  price at the item's quantity, together with other items on the list for the same product
  and buyer that are bought at the same time. A manual price ignores them.
- `PlanOrder.shippingEstimate` is also true when the page states only the cheapest
  delivery without saying it is home delivery.
- `POST /purchases` carries what was on screen: `lines: [{ itemId, offerId, quantity,
  unitDkk }]` and `shippingDkk`. If any of it no longer matches the plan, the answer is
  409 `conflict` and nothing is recorded; the web app then shows the new plan.
- `GET /images/{id}` answers 503 with `Retry-After` while the picture is still being
  fetched, and 404 only when it cannot be had.
- `POST /items/{id}/offers` refuses a shop from another group than the item's.
- A refused API key is recorded as the shop's `lastError`.
