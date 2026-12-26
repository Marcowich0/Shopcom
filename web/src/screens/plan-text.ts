import type { Group, PlanGroup, PlanOrder } from '../api/types.ts'
import { formatDkkShort } from '../lib/format.ts'
import { buyerNames } from '../lib/labels.ts'

export const groupNames: Record<Group, string> = {
  compare: 'All shops',
  bambulab: 'Bambu Lab',
  aliexpress: 'AliExpress',
}

/** Names a group of the plan by who buys it, and by its shop if it has only one. */
export function groupTitle({ buyer, group }: PlanGroup): string {
  return group === 'compare' ? buyerNames[buyer] : `${buyerNames[buyer]}, from ${groupNames[group]}`
}

/** Saved against buying each item where it is cheapest, or the closest other plan. */
export function savingOf(group: PlanGroup): number {
  const simple = group.comparisons.find((other) => other.kind === 'cheapest_per_item')
  const next = simple ?? group.comparisons.toSorted((a, b) => a.totalDkk - b.totalDkk)[0]
  return Math.max(0, next?.savingDkk ?? 0)
}

/** Where the shipping price comes from, in a few words. */
export function shippingText(order: PlanOrder): string {
  if (order.shippingSource === 'default') return 'Estimate. The shop states no price, so 50\u00a0kr. is used'
  if (!order.shippingEstimate) return sourceText(order)
  if (order.shippingSource === 'page') return "Estimate. From the product's page, and may cost more"
  return `Estimate. ${sourceText(order)}`
}

function sourceText(order: PlanOrder): string {
  if (order.shippingSource === 'page') return "From the product's page"
  if (order.shippingDkk === 0) return 'Free above the shop\u2019s limit'
  if (order.freeShippingRemainingDkk) {
    return `Free if you add ${formatDkkShort(order.freeShippingRemainingDkk)} more`
  }
  return "The shop's rule"
}
