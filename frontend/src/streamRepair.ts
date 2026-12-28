import type { Token, Tokens } from "marked"

function lastLine(text: string) {
  return text.slice(text.lastIndexOf("\n") + 1)
}

// Marked strips outer list and quote prefixes from its inline tokens.
function before(text: string, source: string, index: number) {
  let end = text.length
  let pos = source.length
  while (pos > index) {
    const line = source.lastIndexOf("\n", pos - 1)
    if (line < index) break
    pos = line
    end = text.lastIndexOf("\n", end - 1)
  }
  return text.slice(0, end - (pos - index))
}

// A complete link is opaque. An unfinished one can already contain an
// autolink, even one spanning both the label's URL and its destination.
function* fragments(tokens: Token[], offset = 0): Generator<{ token: Token; offset: number }> {
  for (const token of tokens) {
    if (
      (token.type === "strong" || token.type === "em" || token.type === "del") &&
      token.tokens &&
      token.raw.includes("](")
    ) {
      yield* fragments(token.tokens, offset + (token.raw.length - token.text.length) / 2)
    } else {
      yield { token, offset }
    }
    offset += token.raw.length
  }
}

function inline(text: string, tokens: Token[], live: boolean) {
  const source = tokens
    .map(token => token.raw)
    .join("")
    .trimEnd()
  const raw = text.trimEnd()
  if (!source || !lastLine(raw).endsWith(lastLine(source))) return text
  const brackets: { at: number; image: boolean }[] = []
  const markers: { run: string; at: number }[] = []
  let visible = raw
  let cut = source.length
  let math = ""
  scan: for (const { token, offset } of fragments(tokens)) {
    if (token.type === "escape") {
      if (token.raw === math) math = ""
      else if (!math && token.raw === "\\(") math = "\\)"
      else if (!math && token.raw === "\\[") math = "\\]"
    }
    if (math) continue
    const auto = token.type === "link" && token.autolink
    if (!auto && token.type !== "text") continue
    const pattern = auto ? /\](?=\()/g : /\[|\]|`+|\*+|_+|~+|<[A-Za-z/!][^<>\n]*$/g
    for (const match of token.raw.matchAll(pattern)) {
      const run = match[0]
      const at = offset + match.index
      const next = source[at + run.length]
      if (run === "[") {
        brackets.push({ at, image: token.raw[match.index - 1] === "!" })
      } else if (run === "]") {
        const open = brackets.pop()
        if (open === undefined) continue
        if (open.image && (!next || next === "(")) {
          cut = open.at - 1
          break scan
        }
        if (next === "(") {
          visible = before(raw, source, open.at) + source.slice(open.at + 1, at)
          break scan
        }
      } else if (run.startsWith("`")) {
        if (!next) cut = at
        else if (live) visible += (raw.endsWith("`") ? " " : "") + run
        break scan
      } else if (live && !next) {
        cut = at
        break scan
      } else if (live && !/\s/.test(next) && /^(?:\*{1,3}|_{1,3}|~~)$/.test(run)) {
        if (!run.startsWith("_") || !/[\p{L}\p{N}]/u.test(source[at - 1] ?? "")) {
          markers.push({ run, at })
        }
      }
    }
  }

  const image = brackets.find(open => open.image)
  if (image) cut = Math.min(cut, image.at - 1)
  if (cut < source.length) cut = source.slice(0, cut).trimEnd().length
  let close = ""
  for (const { run, at } of markers.reverse()) {
    if (at >= cut) continue
    if (at + run.length === cut) cut = source.slice(0, at).trimEnd().length
    else close += run
  }
  if (cut < source.length) visible = before(raw, source, cut)
  return visible === raw && !close ? text : visible + close + text.slice(raw.length)
}

const partial = /^(?:#{1,6}|[-*+]|\d{1,9}[.)]|=+|--|_{1,2}|\*{2}|`{1,2}|~{1,2}|\${1,2})?$/

function lineContent(text: string) {
  return lastLine(text)
    .trim()
    .replace(/^(?:>[ \t]*)+/, "")
}

// A list or table is still one growing block. Only remove incomplete
// destinations from earlier items, leaving the following siblings visible.
function repairSiblings(
  text: string,
  raw: string,
  parts: (Token | Tokens.TableCell)[],
  active?: Tokens.TableCell,
) {
  let offset = before(text.trimEnd(), raw.trimEnd(), 0).length
  let prefix = text.slice(0, offset)
  for (const part of parts) {
    const source = "raw" in part ? part.raw.trimEnd() : part.text.replaceAll("|", "\\|")
    if (!source.includes("](")) continue
    const at = text.indexOf(source, offset)
    if (at < 0) continue
    const visible =
      "raw" in part
        ? repairBlock(source, part, false)
        : inline(part.text, part.tokens, part === active).replaceAll("|", "\\|")
    prefix += text.slice(offset, at) + visible
    offset = at + source.length
  }
  return prefix + text.slice(offset)
}

function repairBlock(text: string, block: Token | undefined, live: boolean): string {
  if (!text || !block) return text
  while (block?.type === "list" || block?.type === "blockquote") {
    if (block.type === "list" && block.raw.includes("](")) {
      const children = block.items.flatMap((item: Tokens.ListItem) => item.tokens)
      text = repairSiblings(text, block.raw, children.slice(0, -1))
    }
    block = "items" in block ? block.items.at(-1)?.tokens.at(-1) : block.tokens?.at(-1)
  }
  if (block?.type === "code") {
    if (!live || block.codeBlockStyle === "indented" || block.raw.includes("\n")) return text
    return text.slice(0, text.lastIndexOf("\n") + 1)
  }
  if (block?.type === "table") {
    const cells: Tokens.TableCell[] | undefined = block.rows.at(-1)
    const cell = cells?.filter(cell => cell.text).at(-1)
    if (block.raw.includes("](")) {
      const active = live && !text.trimEnd().endsWith("|") ? cell : undefined
      text = repairSiblings(text, block.raw, [block.header, ...block.rows].flat(), active)
    }
    if (!cell) return text
    const row = text.trimEnd()
    if (row.endsWith("|")) return inline(row.slice(0, -1), cell.tokens, false) + text.slice(row.length - 1)
    return inline(text, cell.tokens, live)
  }
  if (live) {
    const tail = text.endsWith("\n") ? text.slice(0, -1) : text
    const line = lineContent(tail)
    const start = tail.lastIndexOf("\n") + 1
    if (line.startsWith("|") || /^:?-/.test(line)) {
      const head = tail.slice(0, start)
      const previous = head.slice(0, -1)
      if (lineContent(previous).startsWith("|")) return previous.slice(0, previous.lastIndexOf("\n") + 1)
      if (line.startsWith("|")) return head
    }
    if (!text.endsWith("\n") && partial.test(line)) return text.slice(0, start)
  }
  return block && "tokens" in block && block.tokens ? inline(text, block.tokens, live) : text
}

export function repairTail(text: string, tokens: Token[], cut: number) {
  // Keep incomplete targets hidden as their paragraph enters the frozen
  // prefix. Existing blocks already in the DOM never come through here.
  if (text.includes("](")) {
    const originalCut = cut
    let offset = 0
    let start = 0
    let repaired = ""
    for (const token of tokens) {
      if (token === tokens.at(-1) || !text.startsWith(token.raw, offset)) break
      const end = offset + token.raw.length
      if (token.raw.includes("](")) {
        const part = repairBlock(token.raw, token, false)
        repaired += text.slice(start, offset) + part
        if (end <= originalCut) cut += part.length - token.raw.length
        start = end
      }
      offset = end
    }
    if (start) text = repaired + text.slice(start)
  }
  return [text.slice(0, cut), repairBlock(text.slice(cut), tokens.at(-1), true)]
}
