import { type FormEvent, useEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router'
import { signIn } from '../api/actions.ts'
import { signedIn, useSignInMethod } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import { keepFocus } from '../lib/focus.ts'
import { findLink, hostOf } from '../lib/link.ts'
import { ConnectionBanner, Note } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Field, TextInput } from '../ui/field.tsx'
import { GoogleMark, Mark } from '../ui/icons.tsx'

/** Shown in place of any screen, at the same address, so nothing asked for is lost. */
export function LoginScreen({ expired }: { expired: boolean }) {
  const method = useSignInMethod()
  const { pathname, search } = useLocation()
  const shared = pathname === '/share' ? sharedLink(search) : null

  useEffect(() => {
    document.title = 'Sign in – Shopcom'
  }, [])

  return (
    <main className="login">
      <div className="login-box">
        <Mark size={56} />
        <h1>Shopcom</h1>
        <p className="login-text">What to buy, and where it costs least.</p>
        <ConnectionBanner at={null} />
        {shared && (
          <Note icon="link">
            <p>Sign in to add the link from {hostOf(shared)}.</p>
          </Note>
        )}
        {expired && !shared && (
          <Note>
            <p>You have been signed out on this device. Sign in to continue.</p>
          </Note>
        )}
        {method === 'google' && <WithGoogle />}
        {method === 'password' && <WithPassword />}
      </div>
    </main>
  )
}

const googleTrouble: Record<string, string> = {
  refused: "That Google account can't use Shopcom. Choose another one.",
  failed: "Signing in with Google didn't work. Try again.",
}

function WithGoogle() {
  const { pathname, search, hash } = useLocation()
  const query = new URLSearchParams(search)
  // The server adds this when it sends the browser back without signing in.
  const trouble = googleTrouble[query.get('google') ?? '']
  query.delete('google')
  const to = `${pathname}${query.size > 0 ? `?${query}` : ''}${hash}`
  return (
    <>
      {trouble && (
        <div role="alert">
          <Note icon="warning">
            <p>{trouble}</p>
          </Note>
        </div>
      )}
      {/* A real page change, not one within the app: the server sends the browser on to Google. */}
      <a className="button" data-look="secondary" href={`/api/session/google?to=${encodeURIComponent(to)}`}>
        <GoogleMark />
        <span>Sign in with Google</span>
      </a>
    </>
  )
}

function WithPassword() {
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [wait, setWait] = useState(0)
  const form = useRef<HTMLFormElement>(null)
  // The first input is only there for password managers.
  const field = () => form.current?.querySelector<HTMLInputElement>('[type=password]')

  useEffect(() => {
    // On a phone, the keyboard would hide the half of the page that says why.
    if (matchMedia('(pointer: fine)').matches) form.current?.querySelector<HTMLElement>('[type=password]')?.focus()
  }, [])

  // Counts down after too many attempts.
  useEffect(() => {
    if (wait <= 0) return
    const timer = setTimeout(() => setWait(wait - 1), 1000)
    return () => clearTimeout(timer)
  }, [wait])

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (wait > 0) return
    if (!password) {
      setError('Type your password.')
      field()?.focus()
      return
    }
    setBusy(true)
    setError(null)
    try {
      await signIn(password)
      signedIn()
      keepFocus()
    } catch (cause) {
      setBusy(false)
      setError((cause as Error).message)
      if (cause instanceof ApiError && cause.code === 'rate_limited') setWait(cause.retryAfter ?? 30)
      else field()?.select()
    }
  }

  return (
    <form ref={form} className="form" onSubmit={(event) => void submit(event)} noValidate>
      {/* Password managers want a name to file the password under. */}
      <input
        className="hidden"
        type="text"
        name="username"
        autoComplete="username"
        value="shopcom"
        readOnly
        tabIndex={-1}
        aria-hidden="true"
      />
      <Field label="Password" error={error}>
        <TextInput
          type="password"
          name="password"
          autoComplete="current-password"
          value={password}
          onChange={(value) => {
            setPassword(value)
            if (wait === 0) setError(null)
          }}
        />
      </Field>
      <Button type="submit" look="primary" busy={busy} aria-disabled={wait > 0 || undefined} writes>
        {wait > 0 ? `Try again in ${duration(wait)}` : 'Sign in'}
      </Button>
    </form>
  )
}

function sharedLink(search: string): string | null {
  const query = new URLSearchParams(search)
  return findLink(query.get('url'), query.get('text'), query.get('title'))
}

const duration = (seconds: number) => (seconds < 90 ? `${seconds} s` : `${Math.ceil(seconds / 60)} min`)
