import { type FormEvent, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import { findLink, hostOf, productNameFrom } from '../lib/link.ts'
import { Note, PageHead } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Field, TextInput } from '../ui/field.tsx'
import { useAdd } from './list.tsx'

/**
 * Where the phone's share menu, or the Apple Shortcut, leads. Any website could link here,
 * so nothing is added before Marc has seen the link and pressed the button.
 */
export function ShareScreen() {
  const [query] = useSearchParams()
  const shared = findLink(query.get('url'), query.get('text'), query.get('title'))
  const title = query.get('title')?.trim()
  const navigate = useNavigate()
  const add = useAdd()

  const confirm = (link: string) => {
    // The list shows it being read. Replaced, so going back doesn't ask again.
    void add(link)
    void navigate('/', { replace: true })
  }

  if (!shared) return <NoLink text={query.get('text')} onLink={confirm} />

  return (
    <div className="share">
      <PageHead title="Add to your list?" />
      <div className="sheet share-link">
        <p className="share-host">{hostOf(shared)}</p>
        <p className="share-name">
          {(title && !findLink(title) ? title : '') || productNameFrom(shared) || 'Product link'}
        </p>
        <p className="share-url">{shared}</p>
      </div>
      <div className="form-actions">
        <Button look="primary" icon="plus" writes onClick={() => confirm(shared)}>
          Add to list
        </Button>
        <Button look="quiet" onClick={() => void navigate('/', { replace: true })}>
          Don't add
        </Button>
      </div>
    </div>
  )
}

function NoLink({ text, onLink }: { text: string | null; onLink: (link: string) => void }) {
  const [url, setUrl] = useState('')
  const [error, setError] = useState<string | null>(null)
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const link = findLink(url)
    if (link) onLink(link)
    else setError("That isn't a link. Copy the address of the product's page.")
  }
  return (
    <div className="share">
      <PageHead title="No link was shared" />
      <Note>
        <p>
          {text
            ? `The app shared "${text.slice(0, 120)}", without a link to a product.`
            : 'Some apps share a picture or a text without the link.'}{' '}
          Copy the link from the shop's page and paste it here.
        </p>
      </Note>
      <form className="form" onSubmit={submit} noValidate>
        <Field label="Product link" error={error}>
          <TextInput
            value={url}
            onChange={setUrl}
            inputMode="url"
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
          />
        </Field>
        <div className="form-actions">
          <Button type="submit" look="primary" writes>
            Add to list
          </Button>
        </div>
      </form>
    </div>
  )
}
