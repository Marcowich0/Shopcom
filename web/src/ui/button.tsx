import type { ButtonHTMLAttributes, ReactNode } from 'react'
import { useConnection, whyNoChanges } from '../lib/connection.ts'
import { Icon, type IconName } from './icons.tsx'
import { toast } from './toast.ts'

type ButtonProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'disabled'> & {
  look?: 'primary' | 'secondary' | 'quiet' | 'danger'
  size?: 'normal' | 'small'
  icon?: IconName
  /** Working: the label stays, so the button keeps its width. */
  busy?: boolean
  /** Set when the button changes something on the server, which needs a connection. */
  writes?: boolean
  children: ReactNode
}

export function Button({
  look = 'secondary',
  size = 'normal',
  icon,
  busy = false,
  writes = false,
  type = 'button',
  className = '',
  onClick,
  children,
  'aria-disabled': disabled,
  ...rest
}: ButtonProps) {
  const connection = useConnection()
  const blocked = writes && connection !== 'ok'
  return (
    <button
      type={type}
      className={`button ${className}`}
      data-look={look}
      data-size={size}
      // Not `disabled`: it stays reachable by keyboard and can say why it doesn't work.
      aria-disabled={busy || blocked || disabled || undefined}
      aria-busy={busy || undefined}
      onClick={(event) => {
        if (busy || blocked) {
          event.preventDefault()
          if (blocked) toast(whyNoChanges[connection])
          return
        }
        if (!disabled) onClick?.(event)
      }}
      {...rest}
    >
      {busy ? <span className="spinner" /> : icon && <Icon name={icon} size={size === 'small' ? 18 : 20} />}
      <span>{children}</span>
    </button>
  )
}

export function IconButton({
  icon,
  label,
  writes = false,
  onClick,
  className = '',
  ...rest
}: Omit<ButtonProps, 'children' | 'icon' | 'look' | 'size'> & { icon: IconName; label: string }) {
  const connection = useConnection()
  const blocked = writes && connection !== 'ok'
  return (
    <button
      type="button"
      className={`icon-button ${className}`}
      aria-label={label}
      title={label}
      aria-disabled={blocked || undefined}
      onClick={(event) => {
        if (blocked) toast(whyNoChanges[connection])
        else onClick?.(event)
      }}
      {...rest}
    >
      <Icon name={icon} />
    </button>
  )
}
