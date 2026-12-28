import { lexer, type Token } from "marked"
import { maskSecrets } from "./privacy"
import { repairTail } from "./streamRepair"
import { markdown } from "./ui"

const drafts = new WeakMap<Element, { text: string; offset: number; end: ChildNode | null }>()

// Only freeze complete top-level blocks. Blank lines inside fences, loose
// lists and indented code can all be part of the still-growing block.
function boundary(text: string, tokens: Token[]) {
  let offset = 0
  let end = 0
  let complete = false
  for (const token of tokens) {
    if (!text.startsWith(token.raw, offset)) break
    offset += token.raw.length
    if (complete && token.type === "space" && token.raw.endsWith("\n")) end = offset
    complete = token.type !== "list" && !(token.type === "code" && token.codeBlockStyle === "indented")
  }
  return end
}

function append(body: Element, text: string) {
  if (!text) return
  const rendered = markdown(text)
  for (const button of rendered.querySelectorAll("pre > button")) button.remove()
  while (rendered.firstChild) body.append(rendered.firstChild)
}

export function streamMarkdown(body: Element, raw: string, assistant: boolean) {
  // Later chunks may turn a previous prefix into a recognised credential.
  const masked = maskSecrets(raw)
  if (assistant && masked && !/(?:`{3}|~{3})[ \t]*dsh-(?:ui|app)\b/i.test(masked)) {
    try {
      const text = masked.replace(/\r\n?/g, "\n")
      const previous = drafts.get(body)
      if (previous?.text === text) return
      // A late reference definition can change the very first paragraph.
      const references = text.includes("]:")
      const prefix = previous && !references && text.startsWith(previous.text) ? previous : undefined
      const offset = prefix?.offset ?? 0
      const tail = text.slice(offset)
      const tokens = lexer(tail)
      const cut = references ? 0 : boundary(tail, tokens)
      body.className = "markdown"
      while (body.lastChild && body.lastChild !== prefix?.end) body.lastChild.remove()
      const [sealed, live] = repairTail(tail, tokens, cut)
      append(body, sealed)
      const end = body.lastChild
      append(body, live)
      drafts.set(body, { text, offset: offset + cut, end })
      return
    } catch {
      // Interrupted or malformed output must remain readable as inert source.
    }
  }
  drafts.delete(body)
  body.className = "plain"
  body.textContent = masked
}
