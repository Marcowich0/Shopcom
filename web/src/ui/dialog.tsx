import { type ReactNode, useEffect, useId, useRef } from 'react'
import { Button, IconButton } from './button.tsx'
import { openDialogs } from './toast.ts'
import { Toaster } from './toaster.tsx'

/**
 * A native modal dialog: the browser keeps focus inside, closes it on Escape and gives
 * focus back. Render it only while it is open. On a phone it is a sheet from the bottom.
 */
export function Dialog({
  title,
  onClose,
  children,
  wide = false,
}: {
  title: string
  onClose: () => void
  children: ReactNode
  wide?: boolean
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  // Something was typed, so a stray tap beside the dialog doesn't throw it away.
  const typed = useRef(false)

  useEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    const opener = document.activeElement
    if (!dialog.open) dialog.showModal()
    openDialogs.change(1)
    // The first field on a computer. On a phone that would push up the keyboard, so the title.
    const field = matchMedia('(pointer: fine)').matches && dialog.querySelector<HTMLElement>('input, textarea')
    ;(field || dialog.querySelector('h2'))?.focus()
    return () => {
      dialog.close()
      openDialogs.change(-1)
      // React removes the dialog before the browser can give the focus back itself.
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus()
    }
  }, [])

  return (
    // A click on the dark area is only a shortcut. Escape and the close button do the same.
    // oxlint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-noninteractive-element-interactions
    <dialog
      ref={ref}
      className="dialog"
      data-wide={wide || undefined}
      aria-labelledby={titleId}
      onCancel={(event) => {
        if (event.target !== ref.current) return
        event.preventDefault()
        onClose()
      }}
      onMouseDown={(event) => {
        if (event.target === ref.current && !typed.current) onClose()
      }}
      onInput={(event) => {
        if (event.target instanceof Element && event.target.closest('form')) typed.current = true
      }}
    >
      <div className="dialog-body">
        <header className="dialog-head">
          <h2 id={titleId} tabIndex={-1}>
            {title}
          </h2>
          <IconButton icon="close" label="Close" onClick={onClose} />
        </header>
        {children}
      </div>
      <Toaster inDialog />
    </dialog>
  )
}

export function ConfirmDialog({
  title,
  confirm,
  onConfirm,
  onClose,
  children,
}: {
  title: string
  confirm: string
  onConfirm: () => void
  onClose: () => void
  children: ReactNode
}) {
  return (
    <Dialog title={title} onClose={onClose}>
      <p className="dialog-text">{children}</p>
      <div className="form-actions">
        <Button look="danger" writes onClick={onConfirm}>
          {confirm}
        </Button>
        <Button look="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Dialog>
  )
}
