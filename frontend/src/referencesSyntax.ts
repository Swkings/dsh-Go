import type { Reference } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"

export interface Query {
  start: number
  end: number
  text: string
  quoted: boolean
}

export interface Choice {
  key: string
  label: string
  detail: string
  mention: string
  kind: "file" | "folder" | "session"
}

// Match only the line and text before a collapsed caret. In the DSH wire
// grammar a quoted folder ends at its slash, without a closing quote.
export function queryAt(input: HTMLTextAreaElement): Query | undefined {
  const end = input.selectionEnd
  if (input.disabled || input.readOnly || !end || input.selectionStart !== end) return
  const line = input.value.slice(input.value.lastIndexOf("\n", end - 1) + 1, end)
  if (!line.includes("@")) return
  const quote = /(?:^|\s)@"([^"]*)$/.exec(line)
  const quoted = quote !== null && !/\/\s/.test(quote[1])
  const match = quoted ? quote : /(?:^|\s)@([^"\s]*)$/.exec(line)
  if (!match) return
  const text = match[1]
  const start = end - text.length - (quoted ? 2 : 1)
  if (
    !quoted &&
    text.startsWith("[") &&
    /^@\[(?:\\.|[^\\\]\n])*\]\(dsh-(?:session|plugin):/.test(input.value.slice(start))
  )
    return
  return { start, end, text, quoted }
}

export function fileChoice(row: Reference, quoted: boolean): Choice | undefined {
  const path = row.path
  if (!path || /[\u0000-\u001f\u007f-\u009f"]/.test(path) || maskSecrets(path) !== path) return
  const slash = path.lastIndexOf("/")
  const text = path + (row.directory ? "/" : "")
  const quote = quoted || /\s/.test(text)
  return {
    key: "f:" + path,
    kind: row.directory ? "folder" : "file",
    label: text.slice(slash + 1),
    detail: path.slice(0, slash + 1),
    mention: quote ? '@"' + text + (row.directory ? "" : '"') : "@" + text,
  }
}

export function sessionChoice(row: Reference): Choice | undefined {
  const { mention, sessionId } = row
  if (
    !sessionId ||
    !mention ||
    !/^@\[(?:\\.|[^\\\]\n])*\]\(dsh-session:[\w-]+\)$/.test(mention) ||
    maskSecrets(mention) !== mention
  )
    return
  return {
    key: "s:" + sessionId,
    kind: "session",
    label: maskSecrets(row.title || sessionId),
    detail: row.sameWorkspace ? tr("当前工作区") : maskSecrets(row.cwd ?? ""),
    mention,
  }
}

export function insert(input: HTMLTextAreaElement, query: Query, mention: string, drill: boolean) {
  const space = !drill && /\s/.test(input.value.charAt(query.end))
  const text = drill || space ? mention : mention + " "
  input.setRangeText(text, query.start, query.end, "end")
  if (space) input.setSelectionRange(input.selectionEnd + 1, input.selectionEnd + 1)
  input.dispatchEvent(new Event("input", { bubbles: true }))
}
