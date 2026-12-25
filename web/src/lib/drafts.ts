// Notes that were typed but not saved yet, by item. They outlive the page of the item and
// a new sign-in, so words are never lost because the server could not take them just then.

const drafts = new Map<number, string>()

export const keepDraft = (id: number, text: string) => void drafts.set(id, text)
export const draftOf = (id: number): string | null => drafts.get(id) ?? null

/** Only when it is still what was saved, and not something typed since. */
export function dropDraft(id: number, saved: string) {
  if (drafts.get(id) === saved) drafts.delete(id)
}

export const clearDrafts = () => drafts.clear()
