import { useEffect, useState } from 'react'
import { useConnection } from './connection.ts'

const mostTries = 12

/**
 * A picture is downloaded from the shop the first time it is asked for, and the server
 * answers 503 until it has it. An `img` can't say why it failed, so this asks.
 * `attempt` is a new number when the picture should be loaded again.
 */
export function usePicture(src: string | null): { attempt: number; missing: boolean; failed: () => void } {
  const [{ of, attempt, state }, setPicture] = useState({ of: src, attempt: 0, state: 'fine' as State })
  const online = useConnection() === 'ok'
  // Another picture starts from the beginning.
  if (of !== src) setPicture({ of: src, attempt: 0, state: 'fine' })

  useEffect(() => {
    if (state !== 'asking' || !src || !online) return
    const stop = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    const settle = (next: State) =>
      setPicture((old) => (old.of === src ? { ...old, attempt: old.attempt + 1, state: next } : old))
    const ask = async (tries: number) => {
      try {
        const response = await fetch(src, { credentials: 'same-origin', signal: stop.signal })
        if (response.ok) settle('fine')
        else if (response.status !== 503 || tries >= mostTries) settle('missing')
        else {
          const wait = Math.min(30, Math.max(2, Number(response.headers.get('Retry-After')) || 2))
          timer = setTimeout(() => void ask(tries + 1), wait * 1000)
        }
      } catch {
        // No connection. It is asked for again when there is one.
      }
    }
    // A file that loads but is no picture would go round in circles.
    if (attempt > 3) settle('missing')
    else void ask(0)
    return () => {
      stop.abort()
      clearTimeout(timer)
    }
    // `attempt` only guards against going in circles.
    // oxlint-disable-next-line react/exhaustive-deps, react/exhaustive-effect-dependencies
  }, [src, state, online])

  return {
    attempt,
    missing: state !== 'fine',
    failed: () => setPicture((old) => ({ ...old, state: 'asking' })),
  }
}

type State = 'fine' | 'asking' | 'missing'
