// The types in docs/api.md. Amounts ending in `Dkk` are integers in øre.

export type Priority = 'now' | 'later'
export type Group = 'compare' | 'bambulab' | 'aliexpress'
export type Buyer = 'personal' | 'company'
export type Stock = 'in_stock' | 'out_of_stock' | 'unknown'
type Money = { minor: number; currency: string }

export type Shop = {
  id: string
  name: string
  group: Group
  readsLinks: boolean
  searches: boolean
  needsKey: boolean
  hasKey: boolean
  shippingFeeDkk: number | null
  freeShippingFromDkk: number | null
  shippingRuleSource: 'user' | 'shop' | null
  lastError: string | null
  retryAt: string | null
}

/** What was done to the listed price: nothing, 25% added, or another country's VAT replaced. */
export type Vat = 'included' | 'added' | 'converted'

export type Offer = {
  id: number
  shopId: string
  shopName: string
  url: string
  name: string
  imageUrl: string | null
  variant: string | null
  priceDkk: number | null
  original: Money | null
  vat: Vat
  vatAdded: boolean
  /** The unit price from a certain quantity, by rising quantity. */
  quantityPrices: { from: number; priceDkk: number }[]
  manual: boolean
  priceAt: string | null
  estimate: boolean
  foundPriceDkk: number | null
  stock: Stock
  delivery: string | null
  shippingDkk: number | null
  state: 'accepted' | 'suggested' | 'rejected'
  matchReason: string | null
  ean: string | null
  mpn: string | null
  checkedAt: string | null
  error: string | null
}

export type ProjectRef = { id: number; name: string }

type ItemStatus = 'ready' | 'searching' | 'needs_variant' | 'needs_price'

export type ItemSummary = {
  id: number
  name: string
  variant: string | null
  imageUrl: string | null
  brand: string | null
  priority: Priority
  quantity: number
  group: Group
  best: {
    offerId: number
    shopId: string
    shopName: string
    priceDkk: number
    stock: Stock
    estimate: boolean
    manual: boolean
  } | null
  offerCount: number
  suggestionCount: number
  status: ItemStatus
  outOfStock: boolean
  createdAt: string
  project: ProjectRef | null
  buyer: Buyer
}

export type Variant = {
  id: string
  name: string
  imageUrl: string | null
  priceDkk: number | null
  stock: Stock
}

export type PriceSeries = {
  shopId: string
  shopName: string
  points: { at: string; priceDkk: number }[]
}

export type SearchedShop = {
  shopId: string
  shopName: string
  result: 'found' | 'none' | 'error' | 'searching'
  message: string | null
}

export type Item = ItemSummary & {
  ean: string | null
  mpn: string | null
  notes: string
  offers: Offer[]
  variants: Variant[]
  history: PriceSeries[]
  searchedShops: SearchedShop[]
}

export type Refresh = { running: boolean; done: number; total: number; lastAt: string | null }

export type PlanLine = {
  itemId: number
  offerId: number
  name: string
  variant: string | null
  imageUrl: string | null
  url: string
  quantity: number
  unitDkk: number
  totalDkk: number
  stock: Stock
  delivery: string | null
  estimate: boolean
  manual: boolean
  priceAt: string | null
}

export type PlanOrder = {
  shopId: string
  shopName: string
  lines: PlanLine[]
  itemsDkk: number
  shippingDkk: number
  totalDkk: number
  shippingSource: 'rule' | 'page' | 'default'
  shippingEstimate: boolean
  estimate: boolean
  freeShippingRemainingDkk: number | null
}

export type PlanComparison = {
  kind: 'cheapest_per_item' | 'single_shop'
  shopName: string | null
  totalDkk: number
  orderCount: number
  savingDkk: number
}

export type PlanTip = {
  itemId: number
  name: string
  imageUrl: string | null
  shopId: string
  shopName: string
  savingDkk: number
  extraDkk: number
}

export type PlanUnavailable = {
  itemId: number
  name: string
  imageUrl: string | null
  reason: 'out_of_stock' | 'no_price' | 'needs_variant'
}

export type PlanGroup = {
  buyer: Buyer
  group: Group
  orders: PlanOrder[]
  itemsDkk: number
  shippingDkk: number
  totalDkk: number
  estimate: boolean
  proven: boolean
  comparisons: PlanComparison[]
  tips: PlanTip[]
  unavailable: PlanUnavailable[]
}

export type Plan = { groups: PlanGroup[]; computedAt: string }

export type Purchase = {
  id: number
  shopId: string
  shopName: string
  buyer: Buyer
  at: string
  lines: {
    itemId: number
    project: ProjectRef | null
    name: string
    variant: string | null
    imageUrl: string | null
    url: string | null
    quantity: number
    unitDkk: number
    totalDkk: number
  }[]
  itemsDkk: number
  shippingDkk: number
  totalDkk: number
  canUndo: boolean
}

/** An amount by who pays it. */
export type Split = { personalDkk: number; companyDkk: number }

/** What was bought for a project, and what is on the list for it. Without shipping. */
export type Costs = {
  spent: Split
  planned: Split
  boughtCount: number
  listCount: number
  unpricedCount: number
}
export type Project = ProjectRef & Costs
export type ProjectsResponse = { projects: Project[]; none: Costs; shipping: Split }

export type Settings = {
  shops: Shop[]
  keys: { farnell: { set: boolean; hint: string | null } }
  rates: { date: string | null }
  version: string
}

export type ItemsResponse = { items: ItemSummary[]; refresh: Refresh }
/** An order that Marc has shared, as he sees it. `path` is the page behind the link. */
export type Share = {
  id: number
  path: string
  shopName: string
  lineCount: number
  totalDkk: number
  createdAt: string
  expiresAt: string
}
export type SharesResponse = { shares: Share[] }

/** What the person who got the link sees. */
export type SharedOrder = {
  shopName: string
  lines: SharedLine[]
  itemsDkk: number
  shippingDkk: number
  shippingEstimate: boolean
  totalDkk: number
  sharedAt: string
  expiresAt: string
}
export type SharedLine = {
  name: string
  variant: string | null
  imageUrl: string | null
  url: string | null
  quantity: number
  unitDkk: number
  totalDkk: number
  estimate: boolean
}

export type PurchasesResponse = { purchases: Purchase[] }

export type ErrorCode =
  | 'invalid'
  | 'unauthorized'
  | 'rate_limited'
  | 'not_found'
  | 'conflict'
  | 'blocked'
  | 'not_product'
  | 'needs_key'
  | 'unreachable'
  | 'internal'

export type NewItem = {
  name: string
  brand?: string
  ean?: string
  mpn?: string
  url?: string
  imageUrl?: string
  shopId?: string
  shopName?: string
  priceDkk?: number
  shippingDkk?: number
  quantity?: number
  priority?: Priority
  notes?: string
}

export type ItemPatch = Partial<
  Pick<ItemSummary, 'name' | 'brand' | 'imageUrl' | 'quantity' | 'priority'> & Pick<Item, 'ean' | 'mpn' | 'notes'>
>

export type NewOffer =
  | { url: string }
  | {
      shopId?: string
      shopName?: string
      url?: string
      priceDkk: number
      shippingDkk?: number
      stock?: Stock
    }

export type OfferPatch = Partial<{
  state: Offer['state']
  priceDkk: number
  shippingDkk: number | null
  stock: Stock
  useFoundPrice: boolean
  automatic: boolean
}>
