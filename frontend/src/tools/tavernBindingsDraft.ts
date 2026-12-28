import type {
  BoundPack,
  PackCastRef,
  PackEdit,
  PackRef,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { requestID } from "../requestID"

export interface BindingRow {
  saved?: BoundPack
  id: string
  ref: PackRef
  enabled: boolean
  removed: boolean
  reset: boolean
  aliases: Map<string, string>
  castImports: Map<string, PackCastRef>
}

// Wails indexes allow missing keys. Every entry actually sent by Go has a value.
function entries<T>(record: Partial<Record<string, T>> | null | undefined) {
  return Object.entries(record ?? {}).map(([key, value]) => [key, value!] as const)
}

export function bindingRow(ref: PackRef, saved?: BoundPack): BindingRow {
  return {
    saved,
    id: saved?.bindingId ?? requestID(),
    ref,
    enabled: saved?.enabled ?? true,
    removed: saved?.removed ?? false,
    reset: false,
    aliases: new Map(entries(saved?.aliases)),
    castImports: new Map(entries(saved?.castImports)),
  }
}

export function aliasesChanged(r: BindingRow) {
  const saved = entries(r.saved?.aliases)
  return saved.length !== r.aliases.size || saved.some(([key, id]) => r.aliases.get(key) !== id)
}

export function castChanged(r: BindingRow) {
  const saved = entries(r.saved?.castImports)
  return (
    saved.length !== r.castImports.size ||
    saved.some(([key, before]) => {
      const now = r.castImports.get(key)
      return now?.domainId !== before.domainId || now.operationId !== before.operationId
    })
  )
}

export function bindingEdits(saved: BoundPack[], rows: BindingRow[]) {
  const edits: PackEdit[] = []
  // Reorder must include tombstones exactly once. New rows don't have a binding ID until commit.
  const order = rows.filter(row => row.saved).map(row => row.id)
  if (order.some((id, i) => id !== saved[i].bindingId)) edits.push({ kind: "reorder", bindingIds: order })
  for (const r of rows) {
    const { id, ref, enabled, removed, reset, saved: before } = r
    if (!before) {
      const create: PackEdit = { kind: "create", clientKey: id, packRef: ref, enabled }
      if (r.aliases.size) create.aliases = Object.fromEntries(r.aliases)
      if (r.castImports.size) create.castImports = Object.fromEntries(r.castImports)
      edits.push(create)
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
    if (aliasesChanged(r)) edits.push({ kind: "setAliases", bindingId: id, aliases: Object.fromEntries(r.aliases) })
    if (castChanged(r))
      edits.push({ kind: "setCastImports", bindingId: id, imports: Object.fromEntries(r.castImports) })
  }
  return edits
}
