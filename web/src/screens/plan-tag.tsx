import { Link } from 'react-router'
import { useData } from '../api/cache.ts'
import type { Plan, PlanGroup } from '../api/types.ts'
import { count, formatDkkShort } from '../lib/format.ts'
import { buyerNames } from '../lib/labels.ts'
import { Price, Skeleton } from '../ui/bits.tsx'
import { Icon } from '../ui/icons.tsx'
import { groupNames, groupTitle, savingOf } from './plan-text.ts'

/** The plan in short, beside the list. Yellow is kept for this one thing: what it costs, and what is saved. */
export function PlanTag() {
  const { data, error, outdated } = useData<Plan>('/plan')
  if (!data) return error ? null : <PlanTagSkeleton />
  const [main, ...others] = data.groups.filter((group) => group.orders.length > 0)
  if (!main) return null
  const saving = savingOf(main)
  const items = main.orders.reduce((sum, order) => sum + order.lines.length, 0)
  const leftOut = data.groups.reduce((sum, group) => sum + group.unavailable.length, 0)
  const updating = outdated && !error
  // Who buys is only worth saying when it can be the company.
  const company = data.groups.some((group) => group.buyer === 'company')
  return (
    <Link to="/plan" className="tag plan-tag" data-outdated={updating || undefined}>
      <span className="tag-label">
        {company && `${buyerNames[main.buyer]}: `}
        {main.group === 'compare'
          ? `Cheapest way to buy ${count(items, 'item')}`
          : `${groupNames[main.group]}, ${count(items, 'item')}`}
      </span>
      <span className="tag-sum">
        <Price dkk={main.totalDkk} className="tag-total" />
        {updating && <span className="tag-updating">Updating…</span>}
      </span>
      <span className="tag-facts">
        <span className="tag-text">{ordersText(main)}</span>
        {saving > 0 && <strong className="tag-saving">You save {formatDkkShort(saving)}</strong>}
      </span>
      {leftOut > 0 && <span className="tag-left-out">{count(leftOut, 'more item')} can't be ordered yet</span>}
      {others.map((group) => (
        <span className="tag-row" key={groupTitle(group)}>
          <span>{company ? groupTitle(group) : groupNames[group.group]}</span>
          <Price dkk={group.totalDkk} />
        </span>
      ))}
      <span className="tag-go">
        <span>See the buying plan</span> <Icon name="next" size={18} />
      </span>
    </Link>
  )
}

function ordersText({ orders, shippingDkk }: PlanGroup): string {
  const about = orders.some((order) => order.shippingEstimate) ? 'about ' : ''
  const shipping = shippingDkk > 0 ? `with ${about}${formatDkkShort(shippingDkk)} shipping` : 'with free shipping'
  return `${count(orders.length, 'order')}, ${shipping}`
}

function PlanTagSkeleton() {
  return (
    <div className="tag plan-tag" data-loading aria-hidden="true">
      <Skeleton width="60%" />
      <Skeleton width="75%" height={34} />
      <Skeleton width="50%" />
    </div>
  )
}
