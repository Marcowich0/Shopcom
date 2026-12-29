# Shopcom: product spec, version 1

Status: approved by Marc for implementation, 2026-12-25.

## Purpose

Shopcom is a private web app that remembers what Marc needs to buy. It finds the
same product at other shops and works out which shops to order from for the lowest
total, including shipping.

Marc's friends and family can use it too, each with a list of their own. It runs at home on
Poseidon, and needs no paid services. Following parcels is
optional, and uses one that costs a little per mail.

**Not in version 1:** alerts, groceries, used goods, gift lists, placing orders, and
lists that several people share. Automatic support for Elgiganten and
RS is also left out, because both block automated requests.

## People

Added by Marc on 2026-12-29. Friends and family can use Shopcom, each with a list of their own.
Where this document says Marc, it means each person, except in this section and where it is about
running Shopcom.

- **Marc invites people** by the address of their Google account, in Settings. Anyone else who
  signs in with Google is refused. Shopcom sends no invitation; Marc sends the link himself.
- **Each person has their own** items, matches, buying plan, projects, purchases, shared orders,
  parcels, mails, shipping rules, and agent token. Nobody can see or change what is someone
  else's, and nothing in the app tells that it exists. This also holds for Marc. He runs the
  server, though, so he could read the database, and the page where people sign in for the first
  time says so.
- **Shared behind the scenes:** what the shops answer. When two people want the same product, a
  shop is asked once, and neither can see that the other has it.
- **Only Marc** can invite and remove people, and change the API keys. Others don't see those
  settings.
- **Reading mails costs Marc money,** since it uses his key for Claude. It is off for a new
  person until Marc switches it on for them.
- **Each person forwards mails to an address of their own,** which Settings shows. It has a random
  part, so that nobody can guess it.
- **At most 200 items** are on one person's list, so that the shops are not asked too much. Marc
  can have more.
- **Removing someone** signs them out everywhere at once, and stops their agent token, mails and
  shared orders. Their data is deleted after 30 days. Inviting them again before that brings it
  back. People can also delete their own data, at once.
- **What there was before** becomes Marc's.
- With a password in place of Google, Shopcom has one person, as before.

## Main flow

1. **Add.** Marc pastes a product link, or shares it from his phone. The app gets
   the name, image, price, stock, barcode (EAN) and manufacturer part number (MPN).
2. **Match.** The app looks for the same product at the other searchable shops.
3. **Prioritise.** Each item is **Buy now** or **Later**, and has a quantity.
   New items start as Buy now, quantity 1.
4. **Recommend.** The app shows the cheapest way to split the Buy now items into
   orders.
5. **Buy.** Marc opens each product at the shop and buys it there. One
   **Purchased** button per shop moves those items to the purchase history, with
   undo.

Prices refresh once a day and when Marc asks.

## Projects and buyers

Added by Marc on 2026-12-26. Each item has two labels, both set by hand:

- **Project:** what it is for, or none. Projects are only for Marc's own overview, and
  never change what is recommended.
- **Buyer:** Personal or Company. These are always separate orders at the shops, each with
  its own plan, shipping and Purchased button. Company prices include VAT too.

New items are Personal, without a project. The same product can be on the list several
times as separate items, each with its own quantity, project and buyer.

Both labels can be corrected after buying. Shipping is not divided between projects; it is
shown as an amount of its own.

## Sharing an order

Added by Marc on 2026-12-26. Mostly for company orders that someone else buys.

- Each order in the buying plan has a **Share** button. It gives a link to a page with
  everything needed to buy that order: shop, pictures, names, variants, quantities, prices
  with VAT, shipping, total, and a link to each product.
- The page needs no login, is in English, and shows only that order.
- It works the same for every shop. Shopcom does not fill the basket at the shop, since that
  would need something special for each one.
- The page shows the order as it was when it was shared. The link stops working after 30
  days, or when Marc stops sharing it. Sharing changes nothing on the list.

## Parcels

Added by Marc on 2026-12-27. An overview of what is on its way, made from the mails that
shops and carriers send.

- **Mails come to Shopcom.** Marc forwards them, by a rule in his mailbox, to an address
  whose mail service hands them over. Shopcom never signs in to a mailbox.
- **An AI reads them,** not fixed rules for each shop: Claude Haiku, through Anthropic's
  API, with Marc's own key. Without a key, mails wait and nothing is sent.
- **Each parcel** shows the shop, how far it is, where it was last, when it is expected, how
  to pick it up, a link to the carrier's tracking, and what was bought if it belongs to a
  purchase in the history. What happened is listed with the mail that told it.
- **Marc has the last word.** He can correct the status and remove a parcel. Every mail can be
  read for 14 days, also those that were not about a parcel.
- A mail can never do more than add or change parcels, whatever it says.
- Not included: a map, and asking the carriers themselves.

## Agents

Added by Marc on 2026-12-27. Marc's own agents can use Shopcom through an MCP server, so
that he can add things while he talks with them.

- They can add and change items, choose a variant, add projects, and look up the list, prices,
  the buying plan and parcels.
- They cannot delete anything, mark it as purchased, share an order or change settings.

## Shops

"Automatic" means the app does it without Marc typing anything.

| Shop | Read a pasted link | Found when searching other shops | Source |
| --- | --- | --- | --- |
| Proshop | Automatic | Yes | Product pages, own search |
| Power | Automatic | Yes | Product pages, public page list (sitemap) |
| Computersalg / CS Megastore | Automatic | Yes | Product pages, own search |
| AV-Cables | Automatic (to be proven) | Yes (to be proven) | The shop's official interface for automated tools |
| Bambu Lab (EU store) | Automatic, Marc picks the variant | No, own group | Product pages |
| AliExpress | Name and image. Price by hand, unless step 2 of the build order finds a way | No, own group | Product pages |
| Farnell (optional) | Only with an API key | Only with an API key | Official product search API |
| Any other shop | Automatic if the page has standard product data | No | Product pages |

**By hand.** Every field can be typed or corrected, so an item from any shop can be
added, including Elgiganten and RS. A price entered by hand shows its date, and is
never overwritten without asking.

**Farnell is optional.** Its product pages block automated requests, so it needs an
API key from Marc. Version 1 must work fully without it, and must not wait for
it. Without a key, a pasted Farnell link still gives the brand and MPN, because both
are part of the link. The other shops can then be searched.

Each shop is its own connector, so adding one does not affect the rest. Mouser and
DigiKey also have official APIs and are the natural next additions.

The app never tries to get around a shop's blocking. It reads slowly, only refreshes
items on the list, and backs off when a shop asks it to.

## Matching

Only the exact same product counts, including colour, size and version.

1. **Same barcode:** accepted automatically. Leading zeros are ignored. Codes that
   start with 2 are ignored, because shops make those up themselves.
2. **Same brand and same MPN:** accepted automatically. This matters for
   electronic parts, which often have no real barcode.
3. **Anything else:** shown as a suggestion that Marc accepts or rejects. The app
   remembers the answer.

A similar MPN is not a match: `ST8000VN002` and `ST8000VN0022` are different drives.

### Test cases from Marc's own links

Prices seen on 2026-12-25.

| Item | Expected result |
| --- | --- |
| SanDisk High Endurance 128 GB (Proshop link) | Same barcode at Computersalg: 292 kr., against 351 kr. at Proshop, before shipping |
| Seagate IronWolf 8 TB `ST8000VN002` (CS Megastore link) | Same barcode at Proshop: 3,156 kr. and not in stock, against 2,843 kr. in stock at CS Megastore |
| Mean Well `UHP-350-24` (Farnell link, no API key) | Brand and MPN are read from the link. Same MPN at Computersalg: 653 kr. Its barcode there is not a real one |
| HBVCAM camera module (AliExpress link) | Name and image are found, price is entered by hand, no comparison |

The links:

- <https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance-microSDSD-100MBs-128GB/2773177>
- <https://www.csmegastore.dk/i/9150907/ironwolf-8tb-nas-3-5in-5400rpm-6gb-s-sata-256mb>
- <https://dk.farnell.com/mean-well/uhp-350-24/power-supply-ac-dc-24v-14-6a/dp/3002717>
- <https://www.aliexpress.com/item/1005009244465273.html>

## Recommendation

- **Goal:** the lowest total for all Buy now items, including shipping and VAT.
  Fewer parcels only matter when they make the total lower. If two plans cost the
  same, the one with fewer orders wins.
- **It must be the true minimum**, not a quick guess. Free-shipping limits mean that
  picking the cheapest shop per item can give a worse total.
- **Stock:** shops without stock are skipped. Delivery time is shown when known. An
  item that is out of stock everywhere is listed separately.
- **Shipping:** home delivery, using the first of these that is known:
  1. the shop's rule, meaning a fee and an optional free-shipping limit, which
     Marc can edit
  2. the shipping stated on the product page; with several items, the highest one
     counts once per order
  3. 50 kr. per order
- **Estimates are marked** as estimates, for both shipping and old prices.
- **VAT:** all prices are shown including Danish VAT. If a shop lists prices without
  VAT, as Farnell does, 25% is added to its prices and shipping.
- **Currency:** everything is shown in DKK. The original price is kept and
  converted with a free daily exchange rate.
- **Later items** never change the plan. They can appear as a tip, such as "Add this
  now and save 50 kr. in shipping".
- **AliExpress and Bambu Lab** items appear as their own groups with their own total.

## Screens

- **List:** all items with image, best price, shop, priority and buyer, and an add field
  on top. Buy now and Later are each divided by project, with a subtotal, and can be
  filtered by project and buyer. Whatever can be done with an item as a whole, such as
  moving, labelling, editing and deleting it, can be done from its row.
- **Item:** prices per shop, matches to confirm, notes and a simple price history.
- **Buying plan:** one card per shop with items, shipping and total, links, and the Share
  and Purchased buttons, for Personal and Company apart. Shows the saving compared with
  other plans, and the orders that are shared now.
- **Shared order:** the page for the person who buys it, without a login.
- **Projects:** what each project has cost, and what is still on the list for it, split
  into Personal and Company.
- **History:** purchased items with price, shop, date, project and buyer.
- **Parcels:** what is on its way, what has arrived, and the mails that came in.
- **Settings:** shops, shipping rules, the token for agents, the address for mails, who is signed
  in, and the password if there is one. For Marc also people, API keys and the token for the mail
  service.

### Quality bar

The app should look and feel like a finished product from a large company, not a
prototype:

- one consistent design system, with light and dark mode
- designed for phone and computer from the start, not shrunk to fit
- proper loading, empty, error and offline states on every screen
- readable by keyboard and screen reader (WCAG AA)
- real data in every review, never placeholder text
- the interface is in English, with Danish number and currency formats

Marc approves the look of the List and Buying plan screens before the other screens
are built.

### Phone

Shopcom can be installed from the browser on Android and iPhone. On Android it
appears in the share menu. iPhones don't support that for web apps, so an Apple
Shortcut does the same job.

## Technical outline

- **Stack:** Go server, React and TypeScript web app, SQLite, in one Docker
  container. This is the same setup as Gamash.
- **Price history** is one row each time a price changes. Nothing more is built
  around it.
- **Deployment:** a `shopcom` stack in the homelab repo. Marc does the Git work there.

### Security

- Shopcom can be reached from the internet, since shared orders must open for anyone who
  has the link. Decided by Marc on 2026-12-26; until then, Cloudflare Access was in front.
- Without signing in, a visitor reaches only the login page and an order that they have
  the link to. Nothing a visitor sends without a login can change anything or make the
  server fetch an address of their choice.
- Agents have a token for each person, which reaches only that person's list. The mail service has
  one, which Marc makes, and which can only hand over mails.
- Everything that belongs to a person is asked for together with who is asking, and a test tries
  every address of the API as someone else.
- People sign in with Google, and only those whom Marc has invited get in. Marc's own address is a
  setting of the server, so that he cannot lock himself out. Decided by Marc on 2026-12-29; until
  then, there was a password. Without the settings for Google, the login is a hashed
  password with limited attempts. Both use secure cookies.
- Cloudflare Access can still be put in front. The server then checks the proof it sends
  with each request, and shared orders only open for those whom Access lets in.
- The app opens links that are pasted in, so it must refuse addresses on the home
  network, including after redirects.
- Keys and passwords are never in the repo.
- The container does not run as root and only has access to its own data folder.

## Build order

1. **Matching engine:** connectors for Proshop, Power, Computersalg and AV-Cables,
   tested on Marc's own links. This is the largest risk, so it comes first.
2. **Bambu Lab, AliExpress and the reader for other shops.** For AliExpress, make one
   short test of whether the price appears when the page loads in an ordinary,
   undisguised browser. If it doesn't, or if AliExpress blocks it, keep typing the
   price by hand.
3. **Recommendation**, tested against a brute-force answer.
4. **Look and feel:** List and Buying plan screens, for Marc's approval.
5. **The rest of the app**, including phone sharing.
6. **Deployment** on Poseidon with Cloudflare Access. Ask Marc before doing anything
   on Poseidon that is not read-only.

7. **Several people**, in two parts that can each be used: first inviting people, with everything
   but parcels, and then parcels with an address for each person. Until then, only Marc has
   parcels. Marc makes a copy of the data before the first part, since it changes the database.

The Farnell connector can be added at any point after step 1, if Marc has a key.

## Findings for the implementer

Observed with plain HTTP requests on 2026-12-25. Shops change their sites, so check
again before relying on any of this.

**Proshop**
- Product pages have JSON-LD with name, image, price, stock, `gtin`, `mpn` and
  `shippingDetails`.
- Search: `https://www.proshop.dk/?s=<query>`, allowed by `robots.txt`. Results
  include unrelated products, so check each candidate's barcode or MPN.
- `sitemap.xml` lists about 316,000 URLs in 19 files. Some are category pages.

**Power**
- Product pages (`/p-<id>/`) have JSON-LD with the same fields. `shippingDetails`
  was missing on an out-of-stock product.
- `robots.txt` disallows `/search/` and `/feeds/`. Use the product sitemaps from
  `/services/sitemap.xml` (about 31,000 URLs) as a local search index.
- The MPN is often not in the URL, so also search by name and confirm on the page.

**Computersalg / CS Megastore**
- `computersalg.dk` and `csmegastore.dk` show the same shop. Product URLs are
  `/i/<id>/<name>`.
- There is no JSON-LD product. Price, availability and MPN are in microdata
  (`itemprop`). The barcode is in the page text as `EAN: <digits>`, and the total
  for one item as `Total inkl. fragt <amount>`.
- Search: `https://www.computersalg.dk/l/0/s?sq=<query>`. The page also contains
  links to unrelated products.
- The sitemap has 293 files and more than a million URLs. Use the search instead.
- URL names are unreliable: the IronWolf test link does not contain the MPN.

**AV-Cables**
- A Shopify shop. Product pages quickly returned `429`, so use the official
  interface described in `https://av-cables.dk/agents.md`.
- The MCP endpoint is listed in `https://av-cables.dk/.well-known/ucp`. Its tools
  include `search_catalog`, `lookup_catalog` and `get_product`. Listing the tools
  worked without signing in, but no search has been run.
- Calls require the URL of an agent profile. The guide also asks server clients to
  identify themselves with Web Bot Auth, and to respect `Retry-After`.
- Prices are integers in øre.

**Bambu Lab**
- `https://eu.store.bambulab.com/products/<name>` has JSON-LD with EUR prices. PLA
  Basic had 43 variants, each with its own offer.

**AliExpress**
- `/item/<id>.html` gives a name and image through `og:title` and `og:image`, and no
  price. Remove the tracking parameters from pasted links.

**Farnell**
- Product pages return `403`. Links have the form
  `/<brand>/<mpn>/<description>/dp/<order code>`.
- API guide: <https://partner.element14.com/docs/Product_Search_API_REST__Description>.
  `dk.farnell.com` is a valid store, and `manuPartNum:` searches by MPN.

**Do not use** PriceRunner or Prisjagt pages as a source. PriceRunner's terms ban
scraping, and Prisjagt's ban most automated collection.

## Open points

- Whether Farnell sells to private customers in Denmark, and whether its key is
  free. Not confirmed.
- Farnell's shipping. Its help page appears to say 90 kr., and free above 580 kr.,
  both without VAT.
- Power's terms have not been found or read. For Proshop, Computersalg and
  AV-Cables, only a keyword search was done, which found no ban on automated reading.
- Whether Bambu Lab's listed EUR prices are right for Denmark, and its shipping.
