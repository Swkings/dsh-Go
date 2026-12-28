import type { Session } from "./api"

export type PendingKind = "approval" | "plan" | "question"
export type SessionAttention = Record<string, PendingKind>
const priority = { approval: 0, plan: 1, question: 2 }

// A child's badge belongs to the conversation in the drawer. Its action
// must still open the precise session that can answer the host request.
export function pendingGroups(rows: Session[], pending: SessionAttention, group: (id: string) => string) {
  const result = new Map<string, { kind: PendingKind; target: Session }>()
  const entries = Object.entries(pending)
  if (!entries.length) return result
  const visible = new Map(rows.map(row => [row.sessionId, row]))
  for (const [id, kind] of entries) {
    const target = visible.get(id)
    if (!target) continue
    let root = target
    for (let depth = 0; depth < 8 && root.origin === "subagent"; depth++) {
      const parent = visible.get(root.parentSessionId)
      if (!parent) break
      root = parent
    }
    const key = group(root.sessionId)
    const current = result.get(key)
    if (!current || priority[kind] < priority[current.kind]) result.set(key, { kind, target })
  }
  return result
}
