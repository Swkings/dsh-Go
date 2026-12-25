import bundled from "../../../app/assets/community/community.json"
import { CommunityFeed } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { maskSecrets } from "../privacy"

function text(value: unknown, max: number, multiline = false) {
  if (typeof value !== "string" || !value.trim()) return
  // Keep the blank line where the user is meant to paste a log or data.
  const clean = multiline ? value.trimStart().replace(/[ \t]+$/gm, "") : value.trim().replace(/\s+/g, " ")
  const safe = maskSecrets(clean)
  return safe.length > max ? safe.slice(0, max - 1) + "…" : safe
}

export function webLink(value: unknown) {
  if (typeof value !== "string") return
  const raw = value.trim()
  if (!/^https:\/\/[^/?#\\\s]/i.test(raw) || /[\x00-\x1f\\]/.test(raw) || maskSecrets(raw) !== raw) return
  try {
    const link = new URL(raw)
    if (link.hostname && !link.username && !link.password) return link.href
  } catch {
    return
  }
}

function list<T>(raw: unknown, read: (item: Record<string, unknown>) => T | undefined) {
  const result: T[] = []
  if (Array.isArray(raw)) {
    for (const entry of raw.slice(0, 50)) {
      if (!entry || typeof entry !== "object") continue
      const item = read(entry)
      if (item) result.push(item)
    }
  }
  return result
}

export function parseFeed(raw: unknown) {
  if (!raw || typeof raw !== "object") return
  const data = raw as Record<string, unknown>
  const revision = data.revision
  if (data.schema !== 1 || typeof revision !== "number" || !Number.isSafeInteger(revision) || revision < 0) return

  return {
    schema: 1,
    revision,
    tagline: text(data.tagline, 40),
    prompts: list(data.prompts, item => {
      const title = text(item.title, 24)
      const prompt = text(item.prompt, 4000, true)
      if (title && prompt) return { title, prompt, summary: text(item.summary, 40), icon: text(item.icon, 24) }
    }),
    plugins: list(data.plugins, item => {
      const name = text(item.name, 214)
      if (name && /^(?:@[a-z0-9][\w.-]*\/)?[a-z0-9][\w.-]*$/.test(name)) return { name, note: text(item.note, 60) }
    }),
    groups: list(data.groups, item => {
      const title = text(item.title, 24)
      const url = webLink(item.url)
      const qr = text(item.qr, 500)
      const copy = text(item.copy, 64)
      if (!title || !(url || qr || copy)) return
      if (qr && (/^(?:[a-z][\w+.-]*:|\/\/)/i.test(qr) || qr.includes("://")) && !webLink(item.qr)) return
      return {
        title,
        url,
        qr,
        copy,
        kind: text(item.kind, 16)?.toLowerCase(),
        subtitle: text(item.subtitle, 40),
      }
    }),
    updates: list(data.updates, item => {
      const title = text(item.title, 40)
      if (
        title &&
        typeof item.date === "string" &&
        /^\d{4}-\d{2}-\d{2}/.test(item.date) &&
        Number.isFinite(Date.parse(item.date))
      )
        return { title, date: item.date, summary: text(item.summary, 120), url: webLink(item.url) }
    }),
  }
}

export type Feed = NonNullable<ReturnType<typeof parseFeed>>
interface State {
  feed: Feed
  source?: string
  fetchedAt?: number
  origin: "bundled" | "cached" | "network"
}

const bundle = parseFeed(bundled)!
const cacheKey = "dsh-go.community"

export function localFeed(): State {
  try {
    const saved = JSON.parse(localStorage.getItem(cacheKey) || "null")
    const feed = parseFeed(saved?.feed)
    if (feed) {
      const newer = feed.revision > bundle.revision
      return {
        feed: newer ? feed : bundle,
        origin: newer ? "cached" : "bundled",
        source: saved.source,
        fetchedAt: saved.fetchedAt,
      }
    }
  } catch {
    // Offline browsing remains available with corrupt or disabled storage.
  }
  return { feed: bundle, origin: "bundled" }
}

export function due(state: State) {
  const now = Date.now()
  const at = state.fetchedAt
  return typeof at !== "number" || now < at || now - at >= 6 * 3600_000
}

export async function refreshFeed(current: State, signal: AbortSignal) {
  const sources = ["github", "jsdelivr", "fastly"]
  const preferred = sources.indexOf(current.source ?? "")
  if (preferred > 0) sources.unshift(...sources.splice(preferred, 1))
  for (const source of sources) {
    if (signal.aborted) return
    const request = CommunityFeed(source)
    const cancel = () => void request.cancel()
    signal.addEventListener("abort", cancel, { once: true })
    let feed: Feed | undefined
    try {
      feed = parseFeed(JSON.parse(await request))
    } catch {
      continue
    } finally {
      signal.removeEventListener("abort", cancel)
    }
    if (!feed || signal.aborted) continue
    const replace =
      feed.revision > current.feed.revision ||
      (feed.revision === current.feed.revision && current.origin === "bundled")
    const state: State = {
      feed: replace ? feed : current.feed,
      origin: replace ? "network" : current.origin,
      source,
      fetchedAt: Date.now(),
    }
    try {
      localStorage.setItem(cacheKey, JSON.stringify(state))
      return { state, saved: true }
    } catch {
      return { state, saved: false }
    }
  }
}
