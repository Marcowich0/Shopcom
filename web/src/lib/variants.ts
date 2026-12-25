import type { Variant } from '../api/types.ts'

/** A choice inside variant names, such as `Refill` or `Filament with spool`. */
export type Facet = { index: number; values: string[] }
export type NamedVariant = Variant & { parts: string[]; title: string }

/** The name without what the filters above it already say. */
export function shortTitle(variant: NamedVariant, facets: Facet[], chosen: Record<number, string>): string {
  const said = facets.filter(({ index }) => chosen[index]).map(({ index }) => variant.parts[index])
  const parts = variant.title.split(', ').filter((part) => !said.includes(part))
  return parts.join(', ') || variant.title
}

/**
 * Shops put several choices in one name: `Jade White (10100) / Refill / 1kg`. When every
 * name has the same shape, parts with a few different values become filters, and parts that
 * never differ are left out.
 */
export function readVariants(variants: Variant[]): { named: NamedVariant[]; facets: Facet[] } {
  const split = variants.map((variant) => variant.name.split(' / ').map((part) => part.trim()))
  const length = split[0]?.length ?? 0
  if (length < 2 || split.some((parts) => parts.length !== length)) {
    return {
      named: variants.map((variant) => ({ ...variant, parts: [variant.name], title: variant.name })),
      facets: [],
    }
  }
  const columns = Array.from({ length }, (_, index) => ({
    index,
    values: [...new Set(split.map((parts) => parts[index] ?? ''))],
  }))
  const varying = columns.filter((column) => column.values.length > 1)
  // The part with the most values is what the list is of. It is searched, not filtered.
  const main = varying.toSorted((a, b) => b.values.length - a.values.length)[0]
  const facets = varying.filter((column) => column !== main && column.values.length <= 6)
  return {
    named: variants.map((variant, row) => {
      const parts = split[row] ?? [variant.name]
      const kept = varying.length > 0 ? varying : columns
      return { ...variant, parts, title: kept.map((column) => parts[column.index]).join(', ') }
    }),
    facets,
  }
}

/** Every word must be somewhere in the name, in any order. */
export function matchesSearch(name: string, search: string): boolean {
  const text = name.toLowerCase()
  return search
    .toLowerCase()
    .split(/\s+/)
    .every((word) => text.includes(word))
}
