/**
 * Call it when what has the focus is about to leave the page. The keyboard then goes on
 * from `next`, or from the heading of the page, and not from the top.
 */
export function keepFocus(next?: Element | null) {
  requestAnimationFrame(() => {
    if (document.activeElement && document.activeElement !== document.body) return
    const target = next?.isConnected ? next : document.querySelector('main h1')
    if (target instanceof HTMLElement) target.focus({ preventScroll: true })
  })
}

/** The same button as `button` in the row after its own, or else in the one before it. */
export function sameInNextRow(button: HTMLElement): Element | null {
  const row = button.closest('li, article')
  const other = row?.nextElementSibling ?? row?.previousElementSibling
  const place = row ? [...row.querySelectorAll('button')].indexOf(button as HTMLButtonElement) : -1
  return other?.querySelectorAll('button')[place] ?? null
}
