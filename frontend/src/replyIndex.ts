import type { ReplySelection } from "./replyVersions"

type Version = ReplySelection["versions"][number]
type ReplyFork = {
  parentSessionId: string
  parentPromptSeq: number
  childSessionId: string
  childPromptSeq?: number | null
  edited?: boolean
}
type Index = { forks?: readonly ReplyFork[] | null; recent?: readonly string[] | null }
type Turn = { versions: Version[]; hasEdits: boolean }

const key = (id: string, seq: number) => seq + ":" + id

export class ReplyIndex {
  private readonly forks = new Map<string, ReplyFork>()
  private readonly roots = new Map<string, string>()
  private readonly turns = new Map<string, Turn>()
  private readonly recent: string[]

  constructor({ forks, recent }: Index = {}) {
    this.recent = [...(recent ?? [])].reverse()
    // Forks arrive in creation order. Every author of the same turn points
    // to a single ordered version list, including edits on inherited prompts.
    for (const fork of forks ?? []) {
      const { parentSessionId: parent, parentPromptSeq: seq, childSessionId: child, childPromptSeq } = fork
      if (child === parent || this.roots.has(child)) continue
      const group = this.drawerGroupId(parent)
      this.roots.set(parent, group)
      this.roots.set(child, group)
      this.forks.set(child, fork)

      const author = this.authorOf(parent, seq)
      const first = key(author, seq)
      let turn = this.turns.get(first)
      if (!turn) {
        turn = { versions: [{ sessionId: author, promptSeq: seq }], hasEdits: false }
        this.turns.set(first, turn)
      }
      if (fork.edited) turn.hasEdits = true
      if (childPromptSeq != null) {
        turn.versions.push({ sessionId: child, promptSeq: childPromptSeq })
        this.turns.set(key(child, childPromptSeq), turn)
      }
    }
  }

  // Only the copied prefix keeps its original seq. The child's replacement
  // can precede or follow the parent's seq after queue edits and fork markers.
  private authorOf(id: string, seq: number): string {
    let fork = this.forks.get(id)
    while (fork && seq < fork.parentPromptSeq && (fork.childPromptSeq == null || seq < fork.childPromptSeq)) {
      id = fork.parentSessionId
      fork = this.forks.get(id)
    }
    return id
  }

  get empty() {
    return this.forks.size === 0
  }

  needsPrompt(id: string) {
    const fork = this.forks.get(id)
    return !!fork && fork.childPromptSeq == null
  }

  drawerGroupId(id: string) {
    return this.roots.get(id) ?? id
  }

  sessionIdsFor(id: string) {
    const group = this.drawerGroupId(id)
    const ids = new Set<string>()
    for (const [member, root] of this.roots) if (root === group) ids.add(member)
    if (!ids.size) ids.add(id)
    return ids
  }

  selectionFor(sessionId: string, promptSeq: number, available?: ReadonlySet<string>): ReplySelection | undefined {
    const author = this.authorOf(sessionId, promptSeq)
    const turn = this.turns.get(key(author, promptSeq))
    if (!turn || turn.versions.length < 2) return
    const visible = (id: string) => id === sessionId || !available || available.has(id)
    const versions: Version[] = []
    let index = -1
    for (const version of turn.versions) {
      let target = this.targetFor(version, visible)
      if (version.sessionId === author && version.promptSeq === promptSeq) {
        index = versions.length
        target ??= { sessionId, promptSeq }
      }
      if (target) versions.push(target)
    }
    if (index >= 0 && versions.length >= 2) return { versions, index, hasEdits: turn.hasEdits }
  }

  private targetFor(version: Version, visible: (id: string) => boolean): Version | undefined {
    const { sessionId, promptSeq } = version
    const group = this.drawerGroupId(sessionId)
    const carries = (id: string) =>
      this.drawerGroupId(id) === group &&
      visible(id) &&
      !this.needsPrompt(id) &&
      this.authorOf(id, promptSeq) === sessionId
    // Keep the last selected continuation. A deleted author can still
    // have surviving descendants with the very same prompt and reply.
    const recent = this.recent.find(carries)
    if (recent) return { sessionId: recent, promptSeq }
    if (visible(sessionId)) return version
    for (const id of this.roots.keys()) if (carries(id)) return { sessionId: id, promptSeq }
  }

  collapse<T extends { sessionId: string }>(rows: readonly T[]): T[] {
    const available = new Set(rows.map(row => row.sessionId))
    const chosen = new Map<string, string>()
    const choose = (id: string) => {
      const root = this.drawerGroupId(id)
      if (!chosen.has(root)) chosen.set(root, id)
    }
    for (const id of this.recent) if (available.has(id) && !this.needsPrompt(id)) choose(id)
    for (const id of available) if (!this.needsPrompt(id)) choose(id)
    return rows.filter(({ sessionId }) => {
      choose(sessionId)
      return chosen.get(this.drawerGroupId(sessionId)) === sessionId
    })
  }
}
