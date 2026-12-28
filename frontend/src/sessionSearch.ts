import { api, type Session } from "./api"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, errorText } from "./ui"

// Keep UTF-16 offsets valid for highlighting, even for dotted İ and non-BMP letters.
function fold(value: string) {
  return value.replace(/[A-Z]|[^\x00-\x7f]/gu, char => {
    const code = char.charCodeAt(0)
    if (code === 0x3000) return " "
    if (code >= 0xff01 && code <= 0xff5e) char = String.fromCharCode(code - 0xfee0)
    const lower = char.toLowerCase()
    return lower.length === char.length ? lower : char
  })
}

function hostKey(value: string) {
  // The host distinguishes repeated words and full-width characters.
  return value.toLowerCase().replace(/\s+/g, " ")
}

export function highlight(target: HTMLElement, text: string, terms: string[], excerpt = false) {
  if (!terms.length) {
    target.textContent = text
    return
  }
  const folded = fold(text)
  const ranges: [number, number][] = []
  for (const term of terms) {
    for (let at = folded.indexOf(term); at !== -1; at = folded.indexOf(term, at + term.length)) {
      ranges.push([at, at + term.length])
    }
  }
  ranges.sort(([a], [b]) => a - b)
  let offset = 0
  if (excerpt && ranges.length && ranges[0][0] > 15) {
    offset = ranges[0][0] - 14
    if (/[\uDC00-\uDFFF]/.test(text[offset])) offset--
    const space = text.indexOf(" ", offset)
    if (space >= offset && space <= offset + 8) offset = space + 1
    target.append("…")
  }
  for (let i = 0; i < ranges.length; i++) {
    let [start, end] = ranges[i]
    while (i + 1 < ranges.length && ranges[i + 1][0] <= end) end = Math.max(end, ranges[++i][1])
    if (start > offset) target.append(text.slice(offset, start))
    target.append(el("mark", "", text.slice(start, end)))
    offset = end
  }
  target.append(text.slice(offset))
}

export interface Match {
  row: Session
  snippet?: string
  contentOnly?: boolean
}

export class SessionSearch {
  private query = ""
  private timer?: number
  private request?: ReturnType<typeof api.searchSessions>
  private hits = new Map<string, string>()
  private partial = false
  private hasMore = false
  private problem = ""
  terms: string[] = []

  constructor(private changed: () => void) {}

  set(text: string, retry = false) {
    const query = text.trim()
    if (!retry && hostKey(query) === hostKey(this.query)) return
    window.clearTimeout(this.timer)
    this.timer = undefined
    void this.request?.cancel()
    this.request = undefined
    this.query = query
    this.terms = [...new Set(fold(query).split(/\s+/).filter(Boolean))]
    this.hits.clear()
    this.partial = this.hasMore = false
    this.problem = ""
    if (!query || query.length > 500) return
    if (retry) void this.run()
    else this.timer = window.setTimeout(() => this.run(), 250)
  }

  private async run() {
    this.timer = undefined
    const pending = api.searchSessions(this.query)
    this.request = pending
    try {
      const result = await pending
      if (pending !== this.request) return
      this.partial = result.partial
      this.hasMore = result.hasMore
      for (const item of result.items ?? []) {
        if (!this.hits.has(item.sessionId)) this.hits.set(item.sessionId, maskSecrets(item.snippet))
      }
    } catch (error) {
      if (pending !== this.request) return
      this.problem = errorText(error)
    }
    this.request = undefined
    this.changed()
  }

  get pending() {
    return this.timer !== undefined || !!this.request
  }

  results(rows: Session[]): Match[] {
    if (!this.terms.length) return rows.map(row => ({ row }))
    const matches: Match[] = []
    const others = new Map<string, Session>()
    for (const row of rows) {
      const fields = fold([row.title, row.cwd, row.sessionId].join("\n"))
      if (this.terms.every(term => fields.includes(term))) {
        matches.push({ row, snippet: this.hits.get(row.sessionId) })
      } else others.set(row.sessionId, row)
    }
    // Only still-visible sessions may appear. Keep local recency, then host rank.
    for (const [id, snippet] of this.hits) {
      const row = others.get(id)
      if (row) matches.push({ row, snippet, contentOnly: true })
    }
    return matches
  }

  status() {
    const line = el("div", "session-search-status")
    line.setAttribute("role", "status")
    if (this.pending) line.append(tr("正在搜索消息…"))
    else if (this.query.length > 500) line.append(tr("正文搜索最多支持 500 个字符。"))
    else if (this.problem === "dsh/search-unavailable") line.append(tr("此主机暂不支持正文搜索。"))
    else if (this.problem) {
      const retry = button(tr("重试"))
      retry.onclick = () => {
        this.set(this.query, true)
        this.changed()
      }
      line.append(this.problem === "dsh/search-timeout" ? tr("正文搜索超时。") : tr("正文搜索失败。"), retry)
    }
    if (this.partial) line.append(tr("仅搜索了部分会话的正文。"))
    if (this.hasMore) line.append(this.partial ? " " : "", tr("还有更多匹配消息，请缩小搜索范围。"))
    return line
  }
}
