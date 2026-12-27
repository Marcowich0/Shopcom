// What the tests share: a server for each test, and the few steps that many of them take.
import { type ChildProcess, spawn } from 'node:child_process'
import { randomInt } from 'node:crypto'
import { once } from 'node:events'
import { mkdtemp, rm } from 'node:fs/promises'
import { type AddressInfo, createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { type APIRequestContext, type APIResponse, expect, type Locator, type Page, test as base } from '@playwright/test'

export { expect }

export const password = 'only-for-the-browser-tests'

/** Links the fake shops know. See internal/app/fakeshops. */
export const links = {
  /** 351 kr. at Proshop, 292 at Computersalg, 329 at Power, matched by barcode. */
  card: 'https://www.proshop.dk/Hukommelseskort/SANDISK-High-Endurance/2773177',
  /** 129 kr. at Power, 139 at Computersalg. */
  plug: 'https://www.power.dk/smart-home/tp-link-tapo-p110/p-1580321/',
  /** 749 kr. at Proshop and 719 at Power. */
  mouse: 'https://www.proshop.dk/Mus/Logitech-MX-Master-3S/3080911',
  /** 119 kr. at AV-Cables. Power has one that may be the same, for 99. */
  cable: 'https://www.av-cables.dk/products/usb-c-kabel-2m',
  /** Out of stock everywhere. */
  soldOut: 'https://www.proshop.dk/Raspberry-Pi/Raspberry-Pi-5-16GB/3322840',
  /** Has variants, priced in euro. */
  filament: 'https://eu.store.bambulab.com/products/pla-basic-filament',
  /** Shows a name and a picture, but no price. */
  camera: 'https://www.aliexpress.com/item/1005009244465273.html',
  /** Refuses to be read by programs. */
  blocked: 'https://www.elgiganten.dk/product/gaming/tastaturer/logitech-g915-x-tastatur/853812',
}

type Item = { id: number; name: string; status: string; priority: 'now' | 'later'; quantity: number }
type Labels = { projectId?: number | null; buyer?: 'personal' | 'company' }

/** One running server with an empty database. */
class Server {
  readonly log: string[] = []
  readonly #process: ChildProcess
  readonly url: string

  private constructor(process: ChildProcess, url: string) {
    this.#process = process
    this.url = url
    for (const stream of [process.stdout, process.stderr]) {
      stream?.on('data', (text: Buffer) => this.log.push(text.toString()))
    }
  }

  static async start(binary: string, data: string): Promise<Server> {
    // An address of its own on this machine. With only a port of its own, two tests that
    // start together could be given the same one, and the second would use the first's server.
    const host = `127.${randomInt(1, 255)}.${randomInt(1, 255)}.${randomInt(1, 255)}`
    const port = String(await freePort(host))
    const process = spawn(binary, {
      env: {
        SHOPCOM_HOST: host,
        SHOPCOM_PORT: port,
        SHOPCOM_DATA: data,
        SHOPCOM_ACCESS_DISABLED: 'true',
        SHOPCOM_PLAIN_HTTP: 'true',
        SHOPCOM_INITIAL_PASSWORD: password,
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    })
    const server = new Server(process, `http://${host}:${port}`)
    await once(process, 'spawn')
    const ready = async () => {
      if (process.exitCode !== null) throw new Error(`the server stopped:\n${server.log.join('')}`)
      return fetch(`${server.url}/api/health`).then((response) => response.ok, () => false)
    }
    await expect.poll(ready, { message: 'the server answers', timeout: 15_000, intervals: [50] }).toBe(true)
    return server
  }

  /** Ends the server, as when the machine at home is switched off. */
  async stop() {
    if (this.#process.exitCode !== null) return
    const ended = once(this.#process, 'exit')
    this.#process.kill('SIGTERM')
    await ended
  }
}

/** A port that nothing uses. */
async function freePort(host: string): Promise<number> {
  const probe = createServer().listen(0, host)
  await once(probe, 'listening')
  const { port } = probe.address() as AddressInfo
  probe.close()
  await once(probe, 'close')
  return port
}

/** The API as a signed-in browser sees it, to get quickly to what a test is about. */
class Api {
  readonly #request: APIRequestContext
  constructor(request: APIRequestContext) {
    this.#request = request
  }

  async #call(method: string, path: string, data?: object): Promise<APIResponse> {
    const response = await this.#request.fetch(`/api${path}`, {
      method,
      headers: { 'X-Shopcom': '1', 'Sec-Fetch-Site': 'same-origin' },
      ...(data && { data }),
    })
    expect(response.ok(), `${method} ${path}: ${response.status()} ${await response.text()}`).toBe(true)
    return response
  }

  /** Signs the browser in without the login screen, which has tests of its own. */
  async signIn() {
    await this.#call('POST', '/session', { password })
  }

  async items(): Promise<Item[]> {
    const { items } = (await (await this.#call('GET', '/items')).json()) as { items: Item[] }
    return items
  }

  /** Puts a link on the list, and waits until the other shops have been searched for it. */
  async add(url: string, more: { priority?: 'now' | 'later'; quantity?: number } = {}): Promise<Item> {
    const item = (await (await this.#call('POST', '/items', { url, ...more })).json()) as Item
    await this.searched()
    return item
  }

  async change(id: number, change: Labels & { priority?: 'now' | 'later'; quantity?: number }) {
    await this.#call('PATCH', `/items/${id}`, change)
  }

  /** Makes a project, and returns its ID. */
  async addProject(name: string): Promise<number> {
    const { id } = (await (await this.#call('POST', '/projects', { name })).json()) as { id: number }
    return id
  }

  /** Puts something on the list that no shop is asked about. */
  async addByHand(name: string) {
    await this.#call('POST', '/items', { name, shopName: 'Corner shop', priceDkk: 5000, priority: 'later' })
  }

  /** Stores a key, with which the fake reader of mails reads. Any will do. */
  async saveClaudeKey() {
    await this.#call('PUT', '/keys/anthropic', { value: 'any-key-will-do' })
  }

  /**
   * Hands over mails as a mail service does, one after the other. The fake reader understands
   * lines such as `Tracking number: 1`. See internal/app/fakeshops/mail.go.
   */
  async mail(...mails: { subject: string; text: string }[]) {
    const { token } = (await (await this.#call('POST', '/tokens/mail')).json()) as { token: string }
    for (const { subject, text } of mails) {
      const response = await this.#request.post('/api/mail', {
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'message/rfc822' },
        data: `From: A shop <post@shop.example>\r\nSubject: ${subject}\r\n\r\n${text}`,
      })
      expect(response.status()).toBe(202)
    }
  }

  async searched() {
    await expect
      .poll(async () => (await this.items()).filter((item) => item.status === 'searching'), {
        message: 'items whose shops are still being searched',
        timeout: 20_000,
      })
      .toEqual([])
  }
}

export const test = base.extend<{ server: Server; api: Api; calm: void }>({
  // oxlint-disable-next-line no-empty-pattern
  server: async ({}, use, info) => {
    const binary = process.env['SHOPCOM_E2E_BINARY']
    if (!binary) throw new Error('Run these tests with `scripts/check.sh e2e`, which builds the server first.')
    const data = await mkdtemp(join(tmpdir(), 'shopcom-e2e-'))
    const server = await Server.start(binary, data)
    await use(server)
    await server.stop()
    await rm(data, { recursive: true, force: true })
    if (info.status !== info.expectedStatus) await info.attach('server.log', { body: server.log.join('') })
  },
  baseURL: async ({ server }, use) => use(server.url),
  api: async ({ context }, use) => use(new Api(context.request)),

  /** In every test: no script fails, the content policy holds, and only Shopcom itself is asked for anything. */
  calm: [
    async ({ context, server }, use) => {
      const trouble: string[] = []
      context.on('weberror', (event) => trouble.push(String(event.error())))
      context.on('console', (message) => {
        // The browser reports each refused request too, and some tests want those.
        if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) {
          trouble.push(message.text())
        }
      })
      context.on('request', (request) => {
        const { origin, protocol } = new URL(request.url())
        if (/^https?:$/.test(protocol) && origin !== server.url) trouble.push(`asked ${request.url()}`)
      })
      await use()
      expect(trouble, 'trouble in the browser').toEqual([])
    },
    { auto: true },
  ],
})

/** The card of one shop in the plan or the history. */
export const order = (page: Page, shop: string, where: Page | Locator = page): Locator =>
  where.getByRole('article').filter({ has: page.getByRole('heading', { name: shop, exact: true }) })

/** An item in the list, or a line in the plan or the history. */
export const row = (page: Page | Locator, name: RegExp): Locator =>
  page.getByRole('listitem').filter({ hasText: name })

/** The buttons for the quantity of a row in the list. A phone shows them after a tap on the number. */
export async function quantityOf(item: Locator): Promise<Locator> {
  const number = item.getByRole('button', { name: /^quantity/i })
  await expect(item).toBeVisible()
  if (await number.isVisible()) await number.click()
  return item.getByRole('group', { name: /^quantity/i })
}

/** Chooses an action from the menu of a row in the list. */
export async function choose(item: Locator, action: RegExp) {
  await item.getByRole('button', { name: /^more/i }).click()
  await item.getByRole('menuitem', { name: action }).click()
}

/** The items of one project in the list, or of no project. */
export const project = (page: Page, name: string): Locator => page.getByRole('list', { name: new RegExp(`^${name}`) })

/** The heading of the page, which says which screen this is. */
export const screen = (page: Page, name: RegExp): Locator => page.getByRole('heading', { level: 1, name })

/** An amount in kroner, anywhere in `where`, with whatever space there is before the currency. */
export const kr = (where: Page | Locator, amount: string): Locator =>
  where.getByText(new RegExp(`(?<![\\d.,])${amount.replaceAll('.', '\\.')}\\s*kr`)).first()
