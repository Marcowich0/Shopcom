import { Link } from 'react-router'
import { useData } from '../api/cache.ts'
import type { Plan, PlanGroup } from '../api/types.ts'
import { count, formatDkkShort } from '../lib/format.ts'
import { Price, Skeleton } from '../ui/bits.tsx'
import { Icon } from '../ui/icons.tsx'
import { groupNames, savingOf } from './plan-text.ts'

/** The plan in short, beside the list. Yellow is kept for this one thing: what it costs, and what is saved. */
export function PlanTag() {
  const { data, error } = useData<Plan>('/plan')
  if (!data) return error ? null : <PlanTagSkeleton />
  const [main, ...others] = data.groups.filter((group) => group.orders.length > 0)
  if (!main) return null
  const saving = savingOf(main)
  return (
    <Link to="/plan" className="tag plan-tag">
      <span className="tag-label">
        {main.group === 'compare' ? 'Cheapest way to buy it all' : groupNames[main.group]}
      </span>
      <Price dkk={main.totalDkk} className="tag-total" />
      <span className="tag-text">{ordersText(main)}</span>
      {saving > 0 && <strong className="tag-saving">You save {formatDkkShort(saving)}</strong>}
      {others.map((group) => (
        <span className="tag-row" key={group.group}>
          <span>{groupNames[group.group]}</span>
          <Price dkk={group.totalDkk} />
        </span>
      ))}
      <span className="tag-go">
        See the buying plan <Icon name="next" size={18} />
      </span>
    </Link>
  )
}

function ordersText({ orders, shippingDkk }: PlanGroup): string {
  const shipping = shippingDkk > 0 ? `with ${formatDkkShort(shippingDkk)} shipping` : 'with free shipping'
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
