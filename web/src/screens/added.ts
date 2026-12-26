import { copyItem } from '../api/actions.ts'
import type { Item, ItemSummary } from '../api/types.ts'
import { itemTitle } from '../lib/format.ts'
import { chooseLabels } from '../lib/labelling.ts'
import { toast, toastError } from '../ui/toast.ts'

/** What came of adding an item, with what may have to be done next. */
export function toastAdded(item: Item, existed: boolean, open: { label: string; run: () => void }) {
  if (existed) {
    const again = { label: 'Add again', run: () => void addAgain(item) }
    toast(`${itemTitle(item)} is already on your list.`, { action: open, extra: again })
  } else {
    const label = { label: 'Set project', run: () => chooseLabels(item.id) }
    toast(`Added ${itemTitle(item)}.`, { action: open, extra: label })
  }
}

/** The same product as a separate item. That is for another project or buyer, so it asks for them. */
export async function addAgain(item: ItemSummary) {
  try {
    const { id } = await copyItem(item.id)
    toast(`Added ${itemTitle(item)} again, as a separate item.`)
    chooseLabels(id)
  } catch (error) {
    toastError(error)
  }
}
