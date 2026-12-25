// Everything Marc can change. Each action shows its result at once where that is safe,
// and puts the old state back if the server says no.

import type { Patch } from '../lib/store.ts'
import { store } from './cache.ts'
import { request, send } from './client.ts'
import type {
  Item,
  ItemPatch,
  ItemsResponse,
  ItemSummary,
  NewItem,
  NewOffer,
  OfferPatch,
  Plan,
  PlanGroup,
  PlanOrder,
  Purchase,
  PurchasesResponse,
  Refresh,
  Settings,
  Shop,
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
  store.invalidate('/plan')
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
      store.invalidate('/plan')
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
  store.invalidate(itemKey(id), '/plan')
}

/** After prices were checked, every item and the plan can be different. */
export function pricesChecked() {
  store.invalidate('/plan', ...store.keys().filter((key) => key.startsWith('/items/')))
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

/**
 * Moves one shop's lines to the history. The server gets what was on screen, and refuses
 * with a `conflict` when that is no longer the plan.
 */
export async function purchase(group: PlanGroup['group'], order: PlanOrder): Promise<Purchase> {
  const { shopId } = order
  const bought = new Set(order.lines.map((line) => line.itemId))
  // Until the server has worked out the plan without these items, the rest of it stands.
  const planLeft = (plan: Plan): Plan => ({
    ...plan,
    groups: plan.groups.map((other) =>
      other.group === group && other.orders.some((o) => o.shopId === shopId)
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
    send: () =>
      send<{ purchase: Purchase }>('POST', '/purchases', {
        shopId,
        group,
        shippingDkk: order.shippingDkk,
        lines: order.lines.map(({ itemId, offerId, quantity, unitDkk }) => ({ itemId, offerId, quantity, unitDkk })),
      }),
    done: (result) => {
      store.update('/items', itemsLeft)
      store.update('/plan', planLeft)
      store.update<PurchasesResponse>('/purchases', (data) => ({
        purchases: [result.purchase, ...data.purchases],
      }))
    },
  })
  store.invalidate('/plan')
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
      store.invalidate('/items', '/plan')
    },
  })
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

export async function saveKey(name: 'farnell', value: string | null): Promise<void> {
  if (value === null) await send('DELETE', `/keys/${name}`)
  else await send('PUT', `/keys/${name}`, { value })
  await store.fetch('/settings')
}

export const changePassword = (current: string, next: string) => send<void>('POST', '/password', { current, next })
export const signIn = (password: string) => send<{ authenticated: true }>('POST', '/session', { password })
export const signOut = () => send<void>('DELETE', '/session')
