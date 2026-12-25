// Loaded as one offline reader chunk. HarmonyOS replaces only pages it owns.
const sources = import.meta.glob<string>(
  [
    "../../../docs/guide/README.md",
    "../../../docs/guide/harmony/README.md",
    "../../../docs/guide/{zh,en}/*.md",
    "../../../docs/guide/harmony/{zh,en}/*.md",
  ],
  { query: "?raw", import: "default", eager: true },
)

export interface Section {
  page: string
  chapter: string
  title: string
  source: string
  plain: string
  slug: string
}

export type Book = ReturnType<typeof readGuide>

function clean(source: string) {
  // The original mobile app's deep links cannot open Wails tools.
  return source
    .replace(/^<!-- nav: .*?-->\r?\n/gm, "")
    .replace(/(?: · |，或点|, or tap |（| \()\[(?:打开|Open)\]\(dshgo:\/\/open\/[\w-]+\)[）)]?/g, "")
    .replace(/\[([^\]]+)\]\(dshgo:\/\/open\/[\w-]+\)/g, "$1")
    .trim()
}

export function readGuide(language: string, harmony: boolean) {
  const lang = language === "zh" ? "zh" : "en"
  const file = (path: string) => {
    const base = "../../../docs/guide/"
    return (harmony ? sources[base + "harmony/" + path] : undefined) ?? sources[base + path]
  }
  const index = file("README.md")
  const version = index.match(/^> (.+)$/m)![1]
  const pages: { start: number; summary: string }[] = []
  const sections: Section[] = []
  for (const [, chapter, locale, page, summary] of index.matchAll(
    /^- \[([^\]]+)\]\((zh|en)\/([\w-]+\.md)\)[:：] *(.+)$/gm,
  )) {
    if (locale !== lang) continue
    pages.push({ start: sections.length, summary })
    const data = clean(file(lang + "/" + page)).split(/^## /m)
    for (const [i, part] of data.entries()) {
      const [heading, ...lines] = part.split(/\r?\n/)
      const title = i ? heading : chapter
      const source = lines.join("\n").trim()
      if (!source) continue
      const plain = source
        .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
        .replace(/\*\*|`|^#+ /gm, "")
        .replace(/\s+/g, " ")
      const slug = heading
        .toLowerCase()
        .replace(/[^\p{L}\p{N}\s_-]/gu, "")
        .replace(/ /g, "-")
      sections.push({ page, chapter, title, source, plain, slug })
    }
  }
  return { lang, version, pages, sections }
}

export function search(book: Book, query: string) {
  const key = query.trim().toLowerCase()
  if (!key)
    return book.pages.map(({ start, summary }) => ({ index: start, summary, title: book.sections[start].chapter }))
  type Result = { index: number; summary: string; title: string }
  const titles: Result[] = [],
    body: Result[] = []
  for (const [index, s] of book.sections.entries()) {
    const first = book.sections[index - 1]?.page !== s.page
    const title = s.title === s.chapter ? s.title : s.chapter + " › " + s.title
    const heading = (first ? title : s.title).toLowerCase().includes(key)
    const at = s.plain.toLowerCase().indexOf(key)
    if (!heading && at < 0) continue
    const left = Math.max(0, at - 36)
    const right = Math.max(left + 150, at + key.length)
    const summary = (left ? "…" : "") + s.plain.slice(left, right) + (right < s.plain.length ? "…" : "")
    const list = heading ? titles : body
    list.push({ index, summary, title })
  }
  return [...titles, ...body]
}

export function location(book: Book, href: string) {
  const [page, slug] = href.split("#")
  // 05-web points to the regular guide's heading. HarmonyOS omits
  // “Open” from that heading but uses the same link.
  const short = slug?.replace(/^(打开|open)-/, "")
  return book.sections.findIndex(s => s.page === page && (!slug || s.slug === slug || s.slug === short))
}
