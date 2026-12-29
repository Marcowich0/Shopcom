# Shopcom

A private web app that remembers what you need to buy. Paste a product link, or share one
from your phone. Shopcom reads the product, finds exactly the same one at other Danish
shops, and works out which shops to order from for the lowest total, shipping included.
You then buy at the shops yourself. What you buy for yourself and for your company is kept in
separate orders, and projects show what each thing you are working on costs. If someone else
does the buying, share an order: they get a link to a page with everything that is in it.
Forward the mails you get about parcels, and Shopcom shows where they are.

It is made for one person, runs at home in one container, and needs no paid services.
Following parcels is optional, and uses Claude, which costs a little per mail.
[docs/spec.md](docs/spec.md) says what it does and why.

## Try it

With Docker, on your own computer:

```sh
docker run --rm --name shopcom -p 127.0.0.1:8080:8080 \
  -e SHOPCOM_ACCESS_DISABLED=true \
  -e SHOPCOM_PLAIN_HTTP=true \
  -e SHOPCOM_INITIAL_PASSWORD='choose a long password' \
  -v shopcom-data:/data \
  ghcr.io/marcowich0/shopcom:latest
```

Then open <http://localhost:8080>. To build the image yourself, run
`docker build -t shopcom .` and use `shopcom` as the last line.

## Run it for real

There are two ways to reach it from the internet. Both need https.

- **With its own login only.** Orders that you share then open for anyone who has the link.
  Everything else needs your [Google account](#sign-in-with-google) or a password. Choose a long
  one that you use nowhere else. Set
  `SHOPCOM_ACCESS_DISABLED=true`, and `SHOPCOM_CLIENT_IP_HEADER` as described below.
- **Behind [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/policies/access/)**,
  which turns strangers away before they reach your server. Shopcom also checks the proof
  that Cloudflare adds to every request. Shared orders then only open for people whom Access
  lets in.

It does not start until you have chosen one. This is the second:

```yaml
services:
  shopcom:
    image: ghcr.io/marcowich0/shopcom:latest
    restart: unless-stopped
    read_only: true
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    environment:
      SHOPCOM_ACCESS_TEAM_DOMAIN: example.cloudflareaccess.com
      SHOPCOM_ACCESS_AUD: ${SHOPCOM_ACCESS_AUD}
      SHOPCOM_INITIAL_PASSWORD: ${SHOPCOM_INITIAL_PASSWORD}
    volumes:
      - ./data:/data
```

- The container runs as user 99 and group 100, and `/data` is all it writes to. A folder
  from the host has to belong to that user first: `chown 99:100 data`.
- It listens on port 8080. Let the Cloudflare tunnel reach it on the container network
  instead of opening a port.
- Images are for linux/amd64. `latest` is the newest version that passed every check, and
  `sha-…` tags stay on one version.

### Settings

They come from environment variables. Everything else is set in the app.

| Variable | Default | |
| --- | --- | --- |
| `SHOPCOM_ACCESS_TEAM_DOMAIN` | | Required with Access. Your team's domain, such as `example.cloudflareaccess.com` |
| `SHOPCOM_ACCESS_AUD` | | Required with Access. The Application Audience (AUD) tag of the Access application |
| `SHOPCOM_INITIAL_PASSWORD` | | The first password, of at least 12 characters. Required until there is one, and ignored after that. Change it in Settings, then remove this variable |
| `SHOPCOM_GOOGLE_CLIENT_ID` | | Sign in with Google in place of the password, see below. Needs the next two |
| `SHOPCOM_GOOGLE_CLIENT_SECRET` | | The secret that belongs to the client ID |
| `SHOPCOM_GOOGLE_EMAIL` | | The address of the one Google account that may sign in |
| `SHOPCOM_ACCESS_DISABLED` | `false` | `true` runs without Cloudflare Access |
| `SHOPCOM_CLIENT_IP_HEADER` | | Without Access: the header in which your proxy puts the visitor's address, such as `Cf-Connecting-Ip` behind Cloudflare. Without it, someone who guesses passwords makes you wait too. The proxy must overwrite what visitors send in it, and Shopcom must not be reachable around the proxy |
| `SHOPCOM_PLAIN_HTTP` | `false` | `true` allows signing in without https. For local use only, and needs the one above |
| `SHOPCOM_UCP_PROFILE_URL` | | Turns on AV-Cables, see below |
| `SHOPCOM_DATA` | `/data` | The folder for the database |
| `SHOPCOM_HOST` | all | The IP address to listen on |
| `SHOPCOM_PORT` | `8080` | The port to listen on |
| `TZ` | `Europe/Copenhagen` | The time zone, for the daily price check |

### Sign in with Google

1. Make a project in the [Google Cloud console](https://console.cloud.google.com/projectcreate),
   and set up its **Google Auth Platform** with the audience **External**. While it is in testing,
   add your account as a test user.
2. Under **Clients**, make a **Web application** with the redirect URI
   `https://shopcom.example.com/api/session/google/callback`, at your own address.
3. Set the three `SHOPCOM_GOOGLE_…` variables. No password is needed then, and an existing one stops
   working. It works again when you remove them.

Your proxy must pass on the `Host` header. If it logs addresses, leave out those that start with
`/api/session/google`, which hold single-use codes.

### Data and backup

Everything is in the data folder. `shopcom.db` holds the list, prices, purchases, pictures,
parcels, mails, settings and API keys, so treat a copy of it as a secret. `power-products.gz` is a
list of Power's products that is fetched again when it is missing.

To back up, stop the container and copy the folder. The newest changes can be in
`shopcom.db-wal`, so a copy of only `shopcom.db` made while it runs may be incomplete. To
restore, put the folder back. A newer Shopcom updates an older database by itself, but an
older one refuses a newer database, so make a copy before you update.

## Shops

| Shop | Reads links | Searched for the same product | Limits |
| --- | --- | --- | --- |
| Proshop | yes | yes | |
| Power | yes | yes | Searched through its public product list, which takes a while to fetch the first time |
| Computersalg, CS Megastore | yes | yes | |
| AV-Cables | with a profile | with a profile | Needs `SHOPCOM_UCP_PROFILE_URL` |
| Farnell | with a key | with a key | Without a key, a link still gives the brand and part number |
| Bambu Lab (EU) | yes | no | You choose the variant. Planned as an order of its own |
| AliExpress | name and picture | no | You type the price. Planned as an order of its own |
| Any other shop | if the page has standard product data | no | Some, such as Elgiganten and RS, refuse automated reading |

What cannot be read can be typed in by hand.

**AV-Cables** answers automated requests through an official interface, which asks for the
public https address of an *agent profile*: a small file that says what the caller can do.
Put a copy of [docs/agent-profile.json](docs/agent-profile.json) on the web and set
`SHOPCOM_UCP_PROFILE_URL` to its address. The shop gets that address with every search, so
use a neutral one that has neither your name nor this project in it. Addresses at GitHub are
refused for that reason.

**Farnell** needs a key for its
[Product Search API](https://partner.element14.com/docs), which you enter in Settings.

Shopcom identifies itself as a program, asks slowly, and stops when a shop asks it to. It
does not work around shops that block it.

## Parcels

Shopcom can follow your parcels from the mails that shops and carriers send you. You need two
things:

1. **A Claude API key** from the [Claude Console](https://platform.claude.com/), entered in
   Settings. Claude Haiku reads each mail. Set a spending limit there if you like. Shopcom
   accepts at most 200 mails in 24 hours.
2. **A way for mails to get in.** Make a mail token in Settings. Shopcom then takes any mail that
   is sent to `/api/mail` as it is:

   ```sh
   curl https://shopcom.example.com/api/mail --data-binary @some-mail.eml \
     -H 'Authorization: Bearer <mail token>' -H 'Content-Type: message/rfc822'
   ```

With a domain at Cloudflare, [Email Routing](https://developers.cloudflare.com/email-routing/)
can do that for free. It takes over all mail for the domain or subdomain it is turned on for, so
do not use one that has a mailbox already. Make an Email Worker with this code, and the secrets
`SHOPCOM_URL` and `SHOPCOM_MAIL_TOKEN`:

```js
export default {
  async email(message, env) {
    const answer = await fetch(`${env.SHOPCOM_URL}/api/mail`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${env.SHOPCOM_MAIL_TOKEN}`, 'Content-Type': 'message/rfc822' },
      body: await new Response(message.raw).arrayBuffer(),
    })
    // Shopcom will never want these, so sending them again does not help.
    if ([400, 413].includes(answer.status)) return
    // An error here makes the sender try again later.
    if (!answer.ok) throw new Error(`Shopcom answered ${answer.status}`)
  },
}
```

Route an address that is hard to guess to it, and let a filter in your mailbox forward mails
about orders there. If your mailbox first sends a code to confirm the address, you find it under
Mails on the Parcels page, also before there is a key.

**What is sent to Anthropic:** the text of each forwarded mail, the parcels you wait for, and the
names of what you marked as purchased in the last 60 days. Nothing is sent without a key. Shopcom
deletes mails after 14 days.

## Agents

Shopcom has an MCP server at `/mcp`, so that an agent can put things on the list while you talk
with it. Make an agent token in Settings, which then shows the command for Claude Code:

```sh
claude mcp add --transport http --scope user shopcom https://shopcom.example.com/mcp \
  --header 'Authorization: Bearer <agent token>'
```

An agent can add and change items, choose variants, add projects, and look up prices, the buying
plan and parcels. It cannot delete anything, mark it as purchased or share it.

Behind Cloudflare Access, both the agent and the mail service also have to send the two headers
of a [service token](https://developers.cloudflare.com/cloudflare-one/access-controls/service-credentials/service-tokens/).

## Development

You need Go and Node in the versions named in `go.mod` and the `Dockerfile`.

```sh
(cd web && npm ci)
scripts/dev.sh --app   # the real server with built-in fake shops, on http://localhost:8098
scripts/check.sh       # everything that CI checks; also takes one part: go, web, e2e, image, repo
```

`scripts/dev.sh` prints the password. For work on the web app, run it without `--app`, and
`npm run dev` in `web` beside it.

Every pull request goes through the same checks. A push to `main` that passes them publishes
the image that was tested. [docs/architecture.md](docs/architecture.md) explains how the code
is put together, and [docs/api.md](docs/api.md) the HTTP API.
