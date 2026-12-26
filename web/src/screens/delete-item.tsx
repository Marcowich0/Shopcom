import type { ItemSummary } from '../api/types.ts'
import { deleteItem } from '../api/actions.ts'
import { itemTitle, variantText } from '../lib/format.ts'
import { ConfirmDialog } from '../ui/dialog.tsx'
import { toast, toastError } from '../ui/toast.ts'

/** Asks before an item is deleted. `onDelete` runs just before it leaves the screen. */
export function DeleteItemDialog({
  item,
  onDelete,
  onClose,
}: {
  item: ItemSummary
  onDelete: () => void
  onClose: () => void
}) {
  const remove = async () => {
    onClose()
    onDelete()
    try {
      await deleteItem(item.id)
      toast(`Removed ${itemTitle(item)}.`)
    } catch (error) {
      toastError(error)
    }
  }
  return (
    <ConfirmDialog title="Delete this item?" confirm="Delete" onConfirm={() => void remove()} onClose={onClose}>
      {item.variant ? `${item.name}, ${variantText(item.variant)},` : item.name} is removed from the list, with its
      prices, notes and price history. This can't be undone.
    </ConfirmDialog>
  )
}
