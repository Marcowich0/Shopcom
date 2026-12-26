import { useSearchParams } from 'react-router'
import { filterQuery, type LabelFilter, readFilter } from './labels.ts'

/** The labels to show, kept in the address of the page. */
export function useLabelFilter(): [LabelFilter, (filter: LabelFilter) => void] {
  const [query, setQuery] = useSearchParams()
  return [readFilter(query), (filter) => setQuery(filterQuery(filter), { replace: true, preventScrollReset: true })]
}
