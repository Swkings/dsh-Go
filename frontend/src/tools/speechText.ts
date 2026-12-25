import { Lexer, type Token } from "marked"
import { maskSecrets, withoutAppNotes } from "../privacy"

// Read the visible words only. Never include a link destination, a code block,
// a table or an image URL in the text submitted to the speech service.
function words(tokens: Token[] = []): string {
  return tokens
    .map(token => {
      switch (token.type) {
        case "text":
          return token.tokens ? words(token.tokens) : token.text
        case "codespan":
        case "escape":
          return token.text
        case "em":
        case "strong":
        case "del":
          return words(token.tokens)
        case "link":
          return token.href === token.text ? "" : words(token.tokens)
        case "list":
          return words(token.items)
        case "list_item":
        case "paragraph":
        case "heading":
        case "blockquote":
          return words(token.tokens) + "\n"
        case "space":
        case "hr":
        case "br":
          return "\n"
        default:
          return ""
      }
    })
    .join("")
}

// Match the original speech chunker. Keep the first piece short and never
// split a UTF-16 surrogate pair at the service's per-piece boundary.
export function speechPieces(markdown: string) {
  const clean = withoutAppNotes(maskSecrets(markdown)).replace(/\$\$[\s\S]*?(?:\$\$|$)/g, " ")
  const text = maskSecrets(words(Lexer.lex(clean)))
    .replace(/https?:\/\/\S+/gi, "")
    .replace(/\n{2,}/g, "\n")
    .trim()
  const pieces: string[] = []
  let offset = 0
  while (offset < text.length) {
    const head = text.slice(offset, offset + 300)
    const want = pieces.length ? 120 : 8
    const ends = [...head.matchAll(/[。！？!?…~～；;\n]+|\.(?=\s)/g)].map(m => m.index + m[0].length)
    let cut = ends.find(end => end >= want)
    if (!pieces.length) {
      const pause = [...head.matchAll(/[，、：；]|[,:](?=\s)/g)].find(m => m.index + 1 >= want)
      if (pause && (!cut || pause.index + 1 < cut)) cut = pause.index + 1
    }
    if (!cut && head.length === 300) {
      const pause = [...head.matchAll(/[，,、：:）)」』]/g)].at(-1)
      cut = ends.at(-1) ?? (pause ? pause.index + 1 : /[\uD800-\uDBFF]$/.test(head) ? 299 : 300)
    }
    cut ??= head.length
    const part = head.slice(0, cut).trim()
    offset += cut
    if (/[\p{L}\p{N}]/u.test(part)) pieces.push(part)
  }
  return pieces
}
