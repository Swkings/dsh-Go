import type { BoundPack, PackEdit, PackRef } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { requestID } from "../requestID"

export interface BindingRow {
  saved?: BoundPack
  id: string
  ref: PackRef
  enabled: boolean
  removed: boolean
  reset: boolean
}

export function bindingRow(ref: PackRef, saved?: BoundPack): BindingRow {
  return {
    saved,
    id: saved?.bindingId ?? requestID(),
    ref,
    enabled: saved?.enabled ?? true,
    removed: saved?.removed ?? false,
    reset: false,
  }
}

export function bindingEdits(saved: BoundPack[], rows: BindingRow[]) {
  const edits: PackEdit[] = []
  // Reorder must include tombstones exactly once. New rows don't have a binding ID until commit.
  const order = rows.filter(row => row.saved).map(row => row.id)
  if (order.some((id, i) => id !== saved[i].bindingId)) edits.push({ kind: "reorder", bindingIds: order })
  for (const { id, ref, enabled, removed, reset, saved: before } of rows) {
    if (!before) {
      edits.push({ kind: "create", clientKey: id, packRef: ref, enabled })
      continue
    }
    if (ref.packVersion !== before.packRef.packVersion) {
      edits.push({ kind: "selectVersion", bindingId: id, packVersion: ref.packVersion })
    }
    if (removed && !before.removed) edits.push({ kind: "remove", bindingId: id })
    else if (enabled !== before.enabled || removed !== before.removed) {
      // Only enabling clears a removal, even if the user immediately pauses the restored row.
      if (before.removed && !enabled) edits.push({ kind: "setEnabled", bindingId: id, enabled: true })
      edits.push({ kind: "setEnabled", bindingId: id, enabled })
    }
    if (reset) edits.push({ kind: "resetOnce", bindingId: id })
  }
  return edits
}
