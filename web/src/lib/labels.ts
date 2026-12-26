import type { Buyer, ItemSummary, ProjectRef } from '../api/types.ts'

// An item has two labels: the project it is for, and who buys it.

export const buyerNames: Record<Buyer, string> = { personal: 'Personal', company: 'Company' }

export type Labels = { project: ProjectRef | null; buyer: Buyer }

/** Which labels to show. `none` is what has no project, and null leaves nothing out. */
export type LabelFilter = { project: number | 'none' | null; buyer: Buyer | null }

export const noFilter: LabelFilter = { project: null, buyer: null }

export const isFiltering = ({ project, buyer }: LabelFilter) => project !== null || buyer !== null

/** The filter is in the address, so that a project can link to it. */
export function readFilter(query: URLSearchParams): LabelFilter {
  const project = query.get('project')
  const buyer = query.get('buyer')
  return {
    project: project === 'none' ? project : project && /^[1-9]\d*$/.test(project) ? Number(project) : null,
    buyer: buyer === 'personal' || buyer === 'company' ? buyer : null,
  }
}

export function filterQuery({ project, buyer }: LabelFilter): string {
  const query = new URLSearchParams()
  if (project !== null) query.set('project', String(project))
  if (buyer !== null) query.set('buyer', buyer)
  const text = query.toString()
  return text && `?${text}`
}

export const inProject = (project: ProjectRef | null, filter: LabelFilter) =>
  filter.project === null || (filter.project === 'none' ? project === null : project?.id === filter.project)

export const ofBuyer = (buyer: Buyer, filter: LabelFilter) => filter.buyer === null || buyer === filter.buyer

export const byName = (a: ProjectRef, b: ProjectRef) => a.name.localeCompare(b.name, 'da', { numeric: true })

/** What the items cost at their best price now, before shipping. */
export function subtotal(items: Pick<ItemSummary, 'best' | 'quantity'>[]): { dkk: number; unpriced: number } {
  let dkk = 0
  let unpriced = 0
  for (const { best, quantity } of items) {
    if (best) dkk += best.priceDkk * quantity
    else unpriced++
  }
  return { dkk, unpriced }
}

/** The items of each project, by name, and last those without one. Their order stays. */
export function byProject<T extends { project: ProjectRef | null }>(items: T[]): { project: ProjectRef | null; items: T[] }[] {
  const groups = new Map<number | null, { project: ProjectRef | null; items: T[] }>()
  for (const item of items) {
    const id = item.project?.id ?? null
    const group = groups.get(id)
    if (group) group.items.push(item)
    else groups.set(id, { project: item.project, items: [item] })
  }
  return [...groups.values()].toSorted((a, b) =>
    a.project && b.project ? byName(a.project, b.project) : Number(!a.project) - Number(!b.project),
  )
}
