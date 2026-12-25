import { useState } from 'react'
import { toastError } from '../ui/toast.ts'

/** Runs an action, says when it is under way, and shows its error. Resolves to whether it worked. */
export function useBusy(): [boolean, (action: () => Promise<unknown>) => Promise<boolean>] {
  const [busy, setBusy] = useState(false)
  const run = async (action: () => Promise<unknown>) => {
    setBusy(true)
    try {
      await action()
      return true
    } catch (error) {
      toastError(error)
      return false
    } finally {
      setBusy(false)
    }
  }
  return [busy, run]
}
