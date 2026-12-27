// Everything Marc can change. Each action shows its result at once where that is safe,
// and puts the old state back if the server says no.

import type { Patch } from '../lib/store.ts'
import type { Labels } from '../lib/labels.ts'
import { store } from './cache.ts'
import { request, send } from './client.ts'
import type {
  Item,
  ItemPatch,
  ItemsResponse,
  ItemSummary,
  KeyName,
  NewItem,
  NewOffer,
  OfferPatch,
  Parcel,
  ParcelsResponse,
  ParcelStatus,
  Plan,
  PlanGroup,
  PlanOrder,
  ProjectRef,
  Purchase,
  PurchasesResponse,
  Refresh,
  Settings,
  Share,
  SharesResponse,
  Shop,
  TokenName,
} from './types.ts'

const itemKey = (id: number) => `/items/${id}`

function summaryOf(item: Item): ItemSummary {
  const { ean: _e, mpn: _m, notes: _n, offers: _o, variants: _v, history: _h, searchedShops: _s, ...rest } = item
  return rest
}

/** Puts an item the server sent everywhere it is shown. */
function keep(item: Item): Item {
  store.set(itemKey(item.id), item)
  store.update<ItemsResponse>('/items', (data) => {
    const known = data.items.some((other) => other.id === item.id)
    return {
      ...data,
      items: known
        ? data.items.map((other) => (other.id === item.id ? summaryOf(item) : other))
        : [summaryOf(item), ...data.items],
    }
  })
  store.invalidate('/plan', '/projects')
  return item
}

// Each patch knows its own data type, as in `Store.mutate`.
// oxlint-disable-next-line typescript/no-explicit-any
const patchItem = (id: number, change: Partial<Item>): Patch<any>[] => [
  { key: itemKey(id), apply: (item: Item) => ({ ...item, ...change }) },
  {
    key: '/items',
    apply: (data: ItemsResponse) => ({
      ...data,
      items: data.items.map((item) => (item.id === id ? { ...item, ...change } : item)),
    }),
  },
]

export async function addItem(body: { url: string } | NewItem): Promise<{ item: Item; existed: boolean }> {
  const { status, data } = await request<Item>('POST', '/items', body)
  return { item: keep(data), existed: status === 200 }
}

export function changeItem(id: number, change: ItemPatch): Promise<Item> {
  const { notes: _notes, ...shown } = change
  return store.mutate({
    scope: itemKey(id),
    patches: patchItem(id, 'notes' in change ? change : shown),
    send: () => send<Item>('PATCH', itemKey(id), change),
    done: keep,
    outdates: 'priority' in change || 'quantity' in change ? ['/plan'] : [],
  })
}

export function labelItem(id: number, labels: Labels): Promise<Item> {
  const { project, buyer } = labels
  return store.mutate({
    scope: itemKey(id),
    patches: patchItem(id, labels),
    send: () => send<Item>('PATCH', itemKey(id), { projectId: project?.id ?? null, buyer }),
    done: keep,
    outdates: ['/plan'],
  })
}

/** Adds an item once more, for another project or buyer. */
export const copyItem = async (id: number): Promise<Item> => keep(await send<Item>('POST', `${itemKey(id)}/copy`))

export function deleteItem(id: number): Promise<void> {
  return store.mutate({
    scope: itemKey(id),
    patches: [
      {
        key: '/items',
        apply: (data: ItemsResponse) => ({ ...data, items: data.items.filter((item) => item.id !== id) }),
      },
    ],
    send: () => send<void>('DELETE', itemKey(id)),
    done: () => {
      store.update<ItemsResponse>('/items', (data) => ({
        ...data,
        items: data.items.filter((item) => item.id !== id),
      }))
      store.remove(itemKey(id))
      store.invalidate('/plan', '/projects')
    },
  })
}

const itemAction = (id: number, path: string, body?: unknown): Promise<Item> =>
  store.mutate({
    scope: itemKey(id),
    patches: [],
    send: () => send<Item>('POST', `${itemKey(id)}/${path}`, body),
    done: keep,
  })

export const chooseVariant = (id: number, variantId: string) => itemAction(id, 'variant', { variantId })
export const searchShops = (id: number) => itemAction(id, 'search')

/** The list says how far the checking is, and it may be over before the first look. */
export async function refreshItem(id: number): Promise<void> {
  await itemAction(id, 'refresh')
  store.invalidate('/items')
  await store.fetch('/items')
  store.invalidate(itemKey(id), '/plan', '/projects')
}

/** After prices were checked, every item and the plan can be different. */
export function pricesChecked() {
  store.invalidate('/plan', '/projects', ...store.keys().filter((key) => key.startsWith('/items/')))
}

export const addOffer = (id: number, offer: NewOffer) => itemAction(id, 'offers', offer)

export function changeOffer(itemId: number, offerId: number, change: OfferPatch): Promise<Item> {
  const { state } = change
  return store.mutate({
    scope: itemKey(itemId),
    patches: state
      ? [
          {
            key: itemKey(itemId),
            apply: (item: Item) => ({
              ...item,
              offers: item.offers.map((offer) => (offer.id === offerId ? { ...offer, state } : offer)),
            }),
          },
        ]
      : [],
    send: () => send<Item>('PATCH', `/offers/${offerId}`, change),
    done: keep,
  })
}

export function deleteOffer(itemId: number, offerId: number): Promise<Item> {
  return store.mutate({
    scope: itemKey(itemId),
    patches: [
      {
        key: itemKey(itemId),
        apply: (item: Item) => ({ ...item, offers: item.offers.filter((offer) => offer.id !== offerId) }),
      },
    ],
    send: () => send<Item>('DELETE', `/offers/${offerId}`),
    done: keep,
  })
}

export async function refreshAll(): Promise<void> {
  const { refresh } = await send<{ refresh: Refresh }>('POST', '/refresh')
  store.update<ItemsResponse>('/items', (data) => ({ ...data, refresh }))
}

/** One shop's order as it is on screen, so that the server can refuse one that has changed. */
const orderBody = ({ group, buyer }: PlanGroup, { shopId, shippingDkk, lines }: PlanOrder) => ({
  shopId,
  buyer,
  group,
  shippingDkk,
  lines: lines.map(({ itemId, offerId, quantity, unitDkk }) => ({ itemId, offerId, quantity, unitDkk })),
})

/** Makes a link to an order for someone else, or finds the one it has already. Changes nothing on the list. */
export async function shareOrder(group: PlanGroup, order: PlanOrder): Promise<Share> {
  const { share } = await send<{ share: Share }>('POST', '/shares', orderBody(group, order))
  store.invalidate('/shares')
  return share
}

export async function stopSharing(id: number): Promise<void> {
  await send<void>('DELETE', `/shares/${id}`)
  store.update<SharesResponse>('/shares', (data) => ({ shares: data.shares.filter((other) => other.id !== id) }))
  store.invalidate('/shares')
}

/**
 * Moves one shop's lines to the history. The server gets what was on screen, and refuses
 * with a `conflict` when that is no longer the plan.
 */
export async function purchase(from: PlanGroup, order: PlanOrder): Promise<Purchase> {
  const { group, buyer } = from
  const { shopId } = order
  const bought = new Set(order.lines.map((line) => line.itemId))
  // Until the server has worked out the plan without these items, the rest of it stands.
  const planLeft = (plan: Plan): Plan => ({
    ...plan,
    groups: plan.groups.map((other) =>
      other.group === group && other.buyer === buyer && other.orders.some((o) => o.shopId === shopId)
        ? {
            ...other,
            orders: other.orders.filter((o) => o.shopId !== shopId),
            itemsDkk: other.itemsDkk - order.itemsDkk,
            shippingDkk: other.shippingDkk - order.shippingDkk,
            totalDkk: other.totalDkk - order.totalDkk,
            comparisons: [],
          }
        : other,
    ),
  })
  const itemsLeft = (data: ItemsResponse): ItemsResponse => ({
    ...data,
    items: data.items.filter((item) => !bought.has(item.id)),
  })

  const { purchase: made } = await store.mutate({
    scope: 'purchases',
    patches: [
      { key: '/plan', apply: planLeft },
      { key: '/items', apply: itemsLeft },
    ],
    send: () => send<{ purchase: Purchase }>('POST', '/purchases', orderBody(from, order)),
    done: (result) => {
      store.update('/items', itemsLeft)
      store.update('/plan', planLeft)
      store.update<PurchasesResponse>('/purchases', (data) => ({
        purchases: [result.purchase, ...data.purchases],
      }))
    },
  })
  store.invalidate('/plan', '/projects')
  return made
}

export function undoPurchase(id: number): Promise<void> {
  const without = (data: PurchasesResponse) => ({
    purchases: data.purchases.filter((other) => other.id !== id),
  })
  return store.mutate({
    scope: 'purchases',
    patches: [{ key: '/purchases', apply: without }],
    send: () => send<void>('DELETE', `/purchases/${id}`),
    done: () => {
      store.update('/purchases', without)
      store.invalidate('/items', '/plan', '/projects')
    },
  })
}

/** Corrects who paid for a purchase, or which project an item in it was for. */
export async function filePurchase(
  id: number,
  change: { buyer: Purchase['buyer'] } | { lines: { itemId: number; projectId: number | null }[] },
): Promise<void> {
  const { purchase: filed } = await send<{ purchase: Purchase }>('PATCH', `/purchases/${id}`, change)
  store.update<PurchasesResponse>('/purchases', (data) => ({
    purchases: data.purchases.map((other) => (other.id === id ? filed : other)),
  }))
  store.invalidate('/projects')
}

/** Makes a project, or finds the one that has this name. */
export async function addProject(name: string): Promise<ProjectRef> {
  const project = await send<ProjectRef>('POST', '/projects', { name })
  store.invalidate('/projects')
  return project
}

/** The name is shown with every item and purchase, so those are asked for again. */
function projectChanged() {
  store.invalidate('/projects', '/items', '/purchases', ...store.keys().filter((key) => key.startsWith('/items/')))
}

export async function renameProject(id: number, name: string): Promise<void> {
  await send<ProjectRef>('PATCH', `/projects/${id}`, { name })
  projectChanged()
}

export async function deleteProject(id: number): Promise<void> {
  await send<void>('DELETE', `/projects/${id}`)
  projectChanged()
}

export async function saveShippingRule(
  shopId: string,
  rule: { shippingFeeDkk: number | null; freeShippingFromDkk: number | null },
): Promise<void> {
  const shop = await send<Shop>('PATCH', `/shops/${shopId}`, rule)
  store.update<Settings>('/settings', (data) => ({
    ...data,
    shops: data.shops.map((other) => (other.id === shop.id ? shop : other)),
  }))
  store.invalidate('/plan')
}

function changeParcels(id: number, change: (all: Parcel[]) => Parcel[], ask: () => Promise<void>): Promise<void> {
  const apply = (data: ParcelsResponse) => ({ ...data, parcels: change(data.parcels) })
  return store.mutate({
    scope: `parcel ${id}`,
    patches: [{ key: '/parcels', apply }],
    send: ask,
    done: () => {
      store.update('/parcels', apply)
      store.invalidate('/parcels')
    },
  })
}

export function setParcelStatus(id: number, status: ParcelStatus): Promise<void> {
  const statusAt = new Date().toISOString()
  return changeParcels(
    id,
    (all) => all.map((parcel) => (parcel.id === id ? { ...parcel, status, statusAt } : parcel)),
    () => send<void>('PATCH', `/parcels/${id}`, { status }),
  )
}

export function deleteParcel(id: number): Promise<void> {
  return changeParcels(
    id,
    (all) => all.filter((parcel) => parcel.id !== id),
    () => send<void>('DELETE', `/parcels/${id}`),
  )
}

/** Reads a mail again that could not be read. */
export async function retryMail(id: number): Promise<void> {
  await send<void>('POST', `/mails/${id}/retry`)
  await store.fetch('/parcels')
}

/** Makes a new token, which replaces the old one. It is only shown now. */
export async function makeToken(name: TokenName): Promise<string> {
  const { token } = await send<{ token: string }>('POST', `/tokens/${name}`)
  await store.fetch('/tokens')
  return token
}

export async function deleteToken(name: TokenName): Promise<void> {
  await send<void>('DELETE', `/tokens/${name}`)
  await store.fetch('/tokens')
}

export async function saveKey(name: KeyName, value: string | null): Promise<void> {
  if (value === null) await send('DELETE', `/keys/${name}`)
  else await send('PUT', `/keys/${name}`, { value })
  await store.fetch('/settings')
}

export const changePassword = (current: string, next: string) => send<void>('POST', '/password', { current, next })
export const signIn = (password: string) => send<{ authenticated: true }>('POST', '/session', { password })
export const signOut = () => send<void>('DELETE', '/session')
