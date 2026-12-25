import { type FormEvent, useEffect, useRef, useState } from 'react'
import { changeItem } from '../api/actions.ts'
import { ApiError } from '../api/client.ts'
import type { Item, ItemPatch } from '../api/types.ts'
import { useConnection } from '../lib/connection.ts'
import { draftOf, dropDraft, keepDraft } from '../lib/drafts.ts'
import { shorten } from '../lib/format.ts'
import { Note } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { Field, TextInput } from '../ui/field.tsx'
import { toast } from '../ui/toast.ts'

/** Notes save themselves, a moment after typing stops and when leaving. */
export function Notes({ item }: { item: Item }) {
  const { id, notes } = item
  // What could not be saved last time is tried again.
  const [draft, setDraft] = useState(() => draftOf(id))
  const [state, setState] = useState<'idle' | 'saving' | 'saved' | 'failed'>('idle')
  const writable = useConnection() === 'ok'
  const pending = useRef(draft)
  const shown = useRef(false)

  const save = async () => {
    const text = pending.current
    if (text === null) return
    pending.current = null
    setState('saving')
    try {
      await changeItem(id, { notes: text })
      dropDraft(id, text)
      if (pending.current !== null) return
      setState('saved')
      setDraft(null)
    } catch (error) {
      if (error instanceof ApiError && error.code === 'not_found') {
        dropDraft(id, text)
        return
      }
      pending.current ??= text
      setState('failed')
      // When signed out, the notes are saved after signing in again.
      const signedOut = error instanceof ApiError && error.code === 'unauthorized'
      if (!shown.current && !signedOut) {
        toast(`Couldn't save the notes for ${shorten(item.name)}. Open it to try again.`, { kind: 'error' })
      }
    }
  }
  const saveNow = useRef(save)
  useEffect(() => {
    saveNow.current = save
  })

  useEffect(() => {
    if (draft === null || pending.current === null) return
    const timer = setTimeout(() => void saveNow.current(), 900)
    return () => clearTimeout(timer)
  }, [draft])

  // Leaving the page or the app must not lose the last words.
  useEffect(() => {
    shown.current = true
    const hide = () => {
      if (document.visibilityState === 'hidden') void saveNow.current()
    }
    document.addEventListener('visibilitychange', hide)
    return () => {
      shown.current = false
      document.removeEventListener('visibilitychange', hide)
      void saveNow.current()
    }
  }, [])

  return (
    <section className="aside-block">
      <div className="notes-head">
        <h2 id="notes-title">Notes</h2>
        <p role="status">
          {state === 'saving' && 'Saving…'}
          {state === 'saved' && 'Saved'}
          {state === 'failed' && "Couldn't save"}
        </p>
      </div>
      <textarea
        className="input"
        aria-labelledby="notes-title"
        rows={4}
        value={draft ?? notes}
        readOnly={!writable}
        placeholder={
          writable ? 'Size, where it goes, what to look out for' : 'Notes can be changed when you are back online'
        }
        onChange={(event) => {
          setDraft(event.target.value)
          pending.current = event.target.value
          keepDraft(id, event.target.value)
          setState('idle')
        }}
        onBlur={() => void save()}
      />
      {state === 'failed' && (
        <Button size="small" writes onClick={() => void save()}>
          Try again
        </Button>
      )}
    </section>
  )
}

export function EditItemDialog({ item, onClose }: { item: Item; onClose: () => void }) {
  // Only what was changed here is sent, also when the item changes meanwhile.
  const [before] = useState(item)
  const [values, setValues] = useState({
    name: before.name,
    brand: before.brand ?? '',
    mpn: before.mpn ?? '',
    ean: before.ean ?? '',
    imageUrl: '',
  })
  const [error, setError] = useState<string | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const bind = (key: keyof typeof values) => ({
    value: values[key],
    onChange: (value: string) => setValues((old) => ({ ...old, [key]: value })),
    autoComplete: 'off',
  })

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!values.name.trim()) {
      setError('Give it a name.')
      return
    }
    const change: ItemPatch = {}
    if (values.name.trim() !== before.name) change.name = values.name.trim()
    for (const key of ['brand', 'mpn', 'ean'] as const) {
      const value = values[key].trim() || null
      if (value !== before[key]) change[key] = value
    }
    if (values.imageUrl.trim()) change.imageUrl = values.imageUrl.trim()
    if (Object.keys(change).length === 0) {
      onClose()
      return
    }
    setBusy(true)
    setFailure(null)
    try {
      await changeItem(item.id, change)
      onClose()
    } catch (cause) {
      setBusy(false)
      setFailure((cause as Error).message)
    }
  }

  return (
    <Dialog title="Edit item" onClose={onClose}>
      <form className="form" onSubmit={(event) => void submit(event)} noValidate>
        <Field label="Product" error={error}>
          <TextInput {...bind('name')} />
        </Field>
        <div className="form-row">
          <Field label="Brand" optional>
            <TextInput {...bind('brand')} />
          </Field>
          <Field label="Part number (MPN)" optional>
            <TextInput {...bind('mpn')} autoCapitalize="characters" spellCheck={false} />
          </Field>
        </div>
        <Field
          label="Barcode (EAN)"
          optional
          hint="The barcode, or the brand with the part number, decides what counts as the same product."
        >
          <TextInput {...bind('ean')} inputMode="numeric" />
        </Field>
        <Field label="New picture" optional hint="The address of a picture on the web. Shopcom keeps its own copy.">
          <TextInput {...bind('imageUrl')} inputMode="url" autoCapitalize="none" spellCheck={false} />
        </Field>
        {failure && (
          <div role="alert">
            <Note kind="bad">
              <p>{failure}</p>
            </Note>
          </div>
        )}
        <div className="form-actions">
          <Button type="submit" look="primary" busy={busy} writes>
            Save
          </Button>
          <Button look="quiet" onClick={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
