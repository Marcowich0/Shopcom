# HTTP API

JSON over HTTP, used only by the web app. All paths start with `/api`. Everything
except `GET /api/health`, `GET /api/session` and `POST /api/session` needs a login.

- Amounts in DKK are integers in øre, in fields ending in `Dkk`. An original price is
  `{ "minor": 1999, "currency": "EUR" }`. Times are RFC 3339 in UTC.
- Missing values are `null`, never left out. Lists are never `null`.
- Errors: a fitting status and `{ "error": { "code": "blocked", "message": "…" } }`.
  The message is plain English that can be shown as it is.
  Codes: `invalid`, `unauthorized`, `rate_limited`, `not_found`, `conflict`,
  `blocked`, `not_product`, `needs_key`, `unreachable`, `internal`.
- Requests that change something need the header `X-Shopcom: 1` and a same-origin
  `Origin` or `Sec-Fetch-Site`.

## Types

```ts
type Priority = 'now' | 'later'
type Group = 'compare' | 'bambulab' | 'aliexpress'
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
  id: number; shopId: string; shopName: string; url: string; name: string
  imageUrl: string | null; variant: string | null
  priceDkk: number | null; original: Money | null   // for one unit, with VAT
  vatAdded: boolean                                  // 25% was added by Shopcom
  manual: boolean; priceAt: string | null
  estimate: boolean                                  // old price
  foundPriceDkk: number | null                       // differs from a manual price; ask Marc
  stock: Stock; delivery: string | null
  shippingDkk: number | null                         // stated on the page
  state: 'accepted' | 'suggested' | 'rejected'
  matchReason: string | null; ean: string | null; mpn: string | null
  checkedAt: string | null; error: string | null
}
type ItemSummary = {
  id: number; name: string; imageUrl: string | null; brand: string | null
  priority: Priority; quantity: number; group: Group
  best: { offerId: number; shopId: string; shopName: string; priceDkk: number
          stock: Stock; estimate: boolean; manual: boolean } | null
  offerCount: number; suggestionCount: number
  status: 'ready' | 'searching' | 'needs_variant' | 'needs_price'
  outOfStock: boolean            // out of stock at every shop
  createdAt: string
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
| `PATCH /items/{id}` | any of `name, brand, ean, mpn, imageUrl, quantity, priority, notes` | `Item` |
| `DELETE /items/{id}` | | 204 |
| `POST /items/{id}/variant` | `{ variantId }` | `Item` |
| `POST /items/{id}/search` | | 202 `Item`. Searches the other shops again |
| `POST /items/{id}/refresh` | | 202 `Item` |
| `POST /items/{id}/offers` | `{ url }` or `{ shopId or shopName, url?, priceDkk, shippingDkk?, stock? }` | 201 `Item` |
| `PATCH /offers/{id}` | any of `state, priceDkk, shippingDkk, stock, useFoundPrice, automatic` | `Item`. `automatic: true` drops a manual price |
| `DELETE /offers/{id}` | | `Item` |
| `POST /refresh` | | 202 `{ refresh: Refresh }`. Refreshes every item |
| `GET /plan` | | `Plan` |
| `POST /purchases` | `{ shopId, group, lines: [{ itemId, offerId }] }` | 201 `{ purchase: Purchase }` |
| `GET /purchases` | | `{ purchases: Purchase[] }`, newest first |
| `DELETE /purchases/{id}` | | 204. Undo: the items go back on the list |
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

```ts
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
  group: Group; orders: PlanOrder[]
  itemsDkk: number; shippingDkk: number; totalDkk: number; estimate: boolean
  proven: boolean
  comparisons: { kind: 'cheapest_per_item' | 'single_shop'; shopName: string | null
                 totalDkk: number; orderCount: number; savingDkk: number }[]
  tips: { itemId: number; name: string; imageUrl: string | null; shopId: string; shopName: string
          savingDkk: number; extraDkk: number }[]
  unavailable: { itemId: number; name: string; imageUrl: string | null
                 reason: 'out_of_stock' | 'no_price' | 'needs_variant' }[]
}
type Plan = { groups: PlanGroup[]; computedAt: string }   // compare first

type Purchase = {
  id: number; shopId: string; shopName: string; at: string
  lines: { name: string; imageUrl: string | null; url: string | null; quantity: number; unitDkk: number; totalDkk: number }[]
  itemsDkk: number; shippingDkk: number; totalDkk: number; canUndo: boolean
}
```
