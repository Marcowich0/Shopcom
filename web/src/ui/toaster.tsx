import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { keepFocus } from '../lib/focus.ts'
import { Icon } from './icons.tsx'
import { dismissToast, openDialogs, type Toast, toastStore } from './toast.ts'

const none: Toast[] = []

/** Stays in the page, so screen readers notice what is put in it. */
export function Toaster({ inDialog = false }: { inDialog?: boolean }) {
  const all = useSyncExternalStore(toastStore.subscribe, toastStore.get)
  const elsewhere = useSyncExternalStore(openDialogs.subscribe, openDialogs.get) > 0 !== inDialog
  const toasts = elsewhere ? none : all
  const region = useRef<HTMLDivElement>(null)
  const [paused, setPaused] = useState(false)

  // A popover is above everything else, dialogs included.
  useEffect(() => {
    const element = region.current
    if (!element) return
    if (element.matches(':popover-open')) element.hidePopover()
    if (toasts.length > 0) element.showPopover()
  }, [toasts])

  return (
    // Time stops while reading or reaching for a button.
    // oxlint-disable-next-line jsx-a11y/no-static-element-interactions
    <div
      ref={region}
      popover="manual"
      className="toaster"
      onPointerEnter={() => setPaused(true)}
      onPointerLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
    >
      <div aria-live="polite" role="status" className="toaster-list">
        {toasts.map((item) => (
          <ToastView key={item.id} item={item} paused={paused} />
        ))}
      </div>
    </div>
  )
}

function ToastView({ item, paused }: { item: Toast; paused: boolean }) {
  useEffect(() => {
    if (paused) return
    const timer = setTimeout(() => dismissToast(item.id), item.action ? 10_000 : item.kind === 'error' ? 9000 : 5000)
    return () => clearTimeout(timer)
  }, [item, paused])

  return (
    <div className="toast" data-kind={item.kind}>
      {item.kind === 'error' && <Icon name="warning" />}
      <p>{item.text}</p>
      {(item.extra || item.action) && (
        <div className="toast-actions">
          {[item.extra, item.action].map(
            (action) =>
              action && (
                <button
                  key={action.label}
                  type="button"
                  className="toast-action"
                  onClick={() => {
                    dismissToast(item.id)
                    keepFocus()
                    action.run()
                  }}
                >
                  {action.label}
                </button>
              ),
          )}
        </div>
      )}
      <button type="button" className="toast-close" aria-label="Dismiss" onClick={() => {
          dismissToast(item.id)
          keepFocus()
        }}
      >
        <Icon name="close" size={16} />
      </button>
    </div>
  )
}
