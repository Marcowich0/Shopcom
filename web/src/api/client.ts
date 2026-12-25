import { setConnection } from '../lib/connection.ts'
import type { ErrorCode } from './types.ts'

/** The server answered, but not with what was asked for. The message can be shown as it is. */
export class ApiError extends Error {
  readonly code: ErrorCode
  readonly status: number
  readonly retryAfter: number | null

  constructor(code: ErrorCode, message: string, status: number, retryAfter: number | null = null) {
    super(message)
    this.code = code
    this.status = status
    this.retryAfter = retryAfter
  }
}

/** The request never got an answer from Shopcom. */
export class ConnectionError extends Error {}

export type Answer<T> = { status: number; data: T }

let onSignedOut: (() => void) | null = null
/** Called when the server no longer accepts the session. */
export function whenSignedOut(callback: () => void) {
  onSignedOut = callback
}

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

export async function request<T>(method: Method, path: string, body?: unknown): Promise<Answer<T>> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['X-Shopcom'] = '1'
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const text = body === undefined ? undefined : JSON.stringify(body)

  let response: Response
  try {
    response = await fetch(`/api${path}`, {
      method,
      headers,
      body: text,
      cache: 'no-store',
      credentials: 'same-origin',
      // The screen shows a change before the server has it. So it is finished even when
      // the page is closed right after it, if it is small enough for the browser.
      keepalive: method !== 'GET' && (text?.length ?? 0) < 30_000,
      // The API never redirects. A redirect is Cloudflare Access asking for a new sign-in.
      redirect: 'manual',
      // Adding a link waits for the shop, which is read slowly on purpose.
      signal: AbortSignal.timeout(method === 'POST' ? 90_000 : 25_000),
    })
  } catch {
    setConnection(navigator.onLine ? 'unreachable' : 'offline')
    throw new ConnectionError(navigator.onLine ? "Shopcom didn't answer. Try again in a moment." : "You're offline.")
  }

  const json = response.headers.get('Content-Type')?.includes('json') ?? false
  const door =
    response.type === 'opaqueredirect' ||
    // Shopcom's own answer when Cloudflare's proof is missing or too old.
    response.status === 403 ||
    (!json && response.status === 401) ||
    (response.ok && response.status !== 204 && !json)
  if (door) {
    setConnection('door')
    throw new ConnectionError('Your sign-in has expired. Reload the page to sign in again.')
  }
  if (!json && response.status >= 500) {
    setConnection('unreachable')
    throw new ConnectionError("Shopcom isn't answering right now. Try again in a moment.")
  }
  setConnection('ok')

  if (response.status === 204) return { status: 204, data: undefined as T }
  let payload: unknown
  try {
    payload = await response.json()
  } catch {
    throw new ApiError('internal', "Shopcom's answer made no sense. Try again.", response.status)
  }
  if (response.ok) return { status: response.status, data: payload as T }

  const { code = 'internal', message = 'Something went wrong. Try again.' } =
    (payload as { error?: { code?: ErrorCode; message?: string } }).error ?? {}
  const retryAfter = Number(response.headers.get('Retry-After')) || null
  const error = new ApiError(code, message, response.status, retryAfter)
  if (response.status === 401 && path !== '/session' && path !== '/password') onSignedOut?.()
  throw error
}

export const get = async <T>(path: string) => (await request<T>('GET', path)).data
export const send = async <T>(method: Method, path: string, body?: unknown) =>
  (await request<T>(method, path, body)).data
