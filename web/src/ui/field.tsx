import { createContext, type InputHTMLAttributes, type ReactNode, use, useId, useState } from 'react'
import { formatAmount, parseDkk } from '../lib/format.ts'
import { useConnection } from '../lib/connection.ts'

type FieldIds = { id: string; describedBy: string | undefined; invalid: boolean }
const FieldContext = createContext<FieldIds | null>(null)

/** A label, its input, a hint and an error, tied together for screen readers. */
export function Field({
  label,
  hint,
  error,
  optional = false,
  className = '',
  children,
}: {
  label: string
  hint?: ReactNode
  error?: string | null
  optional?: boolean
  className?: string
  children: ReactNode
}) {
  const id = useId()
  const describedBy = [hint && `${id}-hint`, error && `${id}-error`].filter(Boolean).join(' ') || undefined
  return (
    <FieldContext value={{ id, describedBy, invalid: !!error }}>
      <div className={`field ${className}`}>
        <label htmlFor={id}>
          {label}
          {optional && <span className="field-optional"> (optional)</span>}
        </label>
        {children}
        {hint && (
          <p className="field-hint" id={`${id}-hint`}>
            {hint}
          </p>
        )}
        {error && (
          <p className="field-error" id={`${id}-error`}>
            {error}
          </p>
        )}
      </div>
    </FieldContext>
  )
}

/** What an input inside a `Field` needs. */
// oxlint-disable-next-line react/only-export-components
export function useFieldProps() {
  const field = use(FieldContext)
  return field
    ? { id: field.id, 'aria-describedby': field.describedBy, 'aria-invalid': field.invalid || undefined }
    : {}
}

export function TextInput({
  value,
  onChange,
  ...rest
}: Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange' | 'value'> & {
  value: string
  onChange: (value: string) => void
}) {
  return (
    <input
      type="text"
      className="input"
      {...useFieldProps()}
      value={value}
      onChange={(event) => onChange(event.target.value)}
      {...rest}
    />
  )
}

/** An amount in kroner, typed the Danish way. Holds text, so read it with `parseDkk`. */
export function AmountInput(props: Parameters<typeof TextInput>[0]) {
  const { value, onChange, onBlur } = props
  return (
    <span className="amount-input">
      <TextInput
        inputMode="decimal"
        autoComplete="off"
        {...props}
        onBlur={(event) => {
          const ore = parseDkk(value)
          if (ore !== null) onChange(formatAmount(ore))
          onBlur?.(event)
        }}
      />
      <span aria-hidden="true">kr.</span>
    </span>
  )
}

export const amountError = 'Type an amount like 1.234,50.'

/** Quantity, 1 to 999. */
export function Stepper({
  value,
  onChange,
  label,
}: {
  value: number
  onChange: (value: number) => void
  label: string
}) {
  const [draft, setDraft] = useState<string | null>(null)
  const writable = useConnection() === 'ok'
  const current = draft ? Number(draft) : value
  const commit = (next: number) => {
    setDraft(null)
    const fitting = Math.min(999, Math.max(1, Math.round(next)))
    if (Number.isFinite(fitting) && fitting !== value) onChange(fitting)
  }
  return (
    <div className="stepper" role="group" aria-label={label}>
      <button
        type="button"
        aria-label="One less"
        aria-disabled={value <= 1 || !writable || undefined}
        onClick={() => writable && commit(value - 1)}
      >
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
          <path d="M3 8h10" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
        </svg>
      </button>
      <input
        inputMode="numeric"
        aria-label={label}
        value={draft ?? value}
        readOnly={!writable}
        onFocus={(event) => event.target.select()}
        onChange={(event) => setDraft(event.target.value.replace(/\D/g, '').slice(0, 3))}
        onBlur={() => draft !== null && commit(draft === '' ? value : Number(draft))}
        onKeyDown={(event) => {
          if (event.key === 'Enter') event.currentTarget.blur()
          if (event.key === 'ArrowUp') commit(current + 1)
          if (event.key === 'ArrowDown') commit(current - 1)
        }}
      />
      <button
        type="button"
        aria-label="One more"
        aria-disabled={value >= 999 || !writable || undefined}
        onClick={() => writable && commit(value + 1)}
      >
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
          <path d="M3 8h10M8 3v10" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
        </svg>
      </button>
    </div>
  )
}

/** One choice of a few, all visible. Native radio buttons, so the arrow keys work. */
export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
  writes = false,
}: {
  label: string
  value: T
  options: { value: T; label: string }[]
  onChange: (value: T) => void
  writes?: boolean
}) {
  const name = useId()
  const offline = useConnection() !== 'ok'
  return (
    <fieldset className="segmented" disabled={writes && offline}>
      <legend className="hidden">{label}</legend>
      {options.map((option) => (
        <label key={option.value}>
          <input type="radio" name={name} checked={value === option.value} onChange={() => onChange(option.value)} />
          <span>{option.label}</span>
        </label>
      ))}
    </fieldset>
  )
}
