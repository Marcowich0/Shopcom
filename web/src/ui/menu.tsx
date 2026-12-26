import { type KeyboardEvent, useLayoutEffect, useRef, useState } from 'react'
import { Button, IconButton } from './button.tsx'
import type { IconName } from './icons.tsx'

export type MenuAction = {
  label: string
  icon: IconName
  /** Gets the button of the menu, which has the focus again by then. */
  run: (opener: HTMLElement) => void
  danger?: boolean
}

/** A button with more actions behind it. The browser closes it on Escape and on a tap elsewhere. */
export function Menu({ label, actions, className = '' }: { label: string; actions: MenuAction[]; className?: string }) {
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  // A press on the button closes an open menu by itself, and the click must not open it again.
  const wasOpen = useRef(false)
  const opener = () => box.current?.querySelector('button')

  useLayoutEffect(() => {
    const element = menu.current
    const button = box.current?.querySelector('button')
    if (!open || !element || !button) return
    element.showPopover()
    const at = button.getBoundingClientRect()
    const { offsetWidth: width, offsetHeight: height } = element
    const gap = 4
    const below = at.bottom + gap
    element.style.left = `${Math.max(gap, at.right - width)}px`
    element.style.top = `${below + height <= window.innerHeight - gap ? below : Math.max(gap, at.top - gap - height)}px`
    element.querySelector('button')?.focus({ preventScroll: true })
    // It stands still while the page moves, so it would lose its button.
    const leave = (event: Event) => {
      if (!(event.target instanceof Node && element.contains(event.target))) setOpen(false)
    }
    window.addEventListener('scroll', leave, true)
    window.addEventListener('resize', leave)
    return () => {
      window.removeEventListener('scroll', leave, true)
      window.removeEventListener('resize', leave)
    }
  }, [open, box, menu])

  const close = () => {
    menu.current?.hidePopover()
    opener()?.focus({ preventScroll: true })
    setOpen(false)
  }

  const move = (event: KeyboardEvent) => {
    const buttons = [...(menu.current?.querySelectorAll('button') ?? [])]
    const here = buttons.indexOf(document.activeElement as HTMLButtonElement)
    const to = { ArrowDown: here + 1, ArrowUp: here - 1, Home: 0, End: -1 }[event.key]
    if (event.key === 'Tab') close()
    if (to === undefined) return
    event.preventDefault()
    buttons.at(to % buttons.length)?.focus()
  }

  return (
    <div className={`menu-box ${className}`} ref={box}>
      <IconButton
        icon="more"
        label={label}
        title="More"
        aria-haspopup="menu"
        aria-expanded={open}
        onPointerDown={() => (wasOpen.current = open)}
        onClick={() => {
          if (!wasOpen.current) setOpen(true)
          wasOpen.current = false
        }}
      />
      {open && (
        <div
          ref={menu}
          popover="auto"
          role="menu"
          tabIndex={-1}
          aria-label={label}
          className="menu"
          onKeyDown={move}
          onToggle={(event) => event.newState === 'closed' && setOpen(false)}
        >
          {actions.map((action) => (
            <Button
              key={action.label}
              role="menuitem"
              tabIndex={-1}
              look="quiet"
              icon={action.icon}
              data-danger={action.danger}
              writes
              onClick={() => {
                const button = opener()
                close()
                if (button) action.run(button)
              }}
            >
              {action.label}
            </Button>
          ))}
        </div>
      )}
    </div>
  )
}
