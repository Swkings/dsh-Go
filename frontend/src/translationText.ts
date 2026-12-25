// String offsets are UTF-16 units, as in the host's cotTranslation contract.
export function fragments(source: string, running: boolean, limit: number) {
  const result: { text: string; suffix: string; complete: boolean }[] = []
  const paragraphs = source.split(/(\r?\n(?:[\t ]*\r?\n)+)/)
  for (let i = 0; i < paragraphs.length; i += 2) {
    const paragraph = paragraphs[i]
    let start = 0
    while (paragraph.length - start > limit) {
      let end = start + limit
      if (/[\uD800-\uDBFF]/.test(paragraph[end - 1])) end--
      if (end === start) {
        // A one-unit limit cannot accommodate this character.
        result.push({ text: paragraph.slice(start, start + 2), suffix: "", complete: false })
        start += 2
        continue
      }
      const gap = /\s+\S*$/.exec(paragraph.slice(start, end))
      if (gap?.index) end = start + gap.index
      const space = /\s+/y
      space.lastIndex = end
      const suffix = space.exec(paragraph)?.[0] ?? ""
      result.push({ text: paragraph.slice(start, end), suffix, complete: true })
      start = end + suffix.length
    }
    result.push({
      text: paragraph.slice(start),
      suffix: paragraphs[i + 1] ?? "",
      complete: !running || i + 1 < paragraphs.length,
    })
  }
  return result
}

const han = /\p{Script=Han}/gu
const latin = /\p{Script=Latin}+/gu
const foreign =
  /(?!\p{Script=Han}|\p{Script=Latin}|\p{Script=Greek}|\p{Script=Common})\p{L}|\p{Script=Greek}{2,}/gu
const scripts: Record<string, RegExp> = {
  ja: /\p{Script=Katakana}|\p{Script=Hiragana}/gu,
  ko: /\p{Script=Hangul}/gu,
  ru: /\p{Script=Cyrillic}/gu,
}
const count = (s: string, re: RegExp) => s.match(re)?.length ?? 0

export function needsTranslation(source: string, target: string) {
  const lang = target.toLowerCase().split(/[-_]/)[0]
  const ideographs = count(source, han),
    words = count(source, latin)
  const own = scripts[lang]
  const others = source.match(foreign) ?? []
  if (own) {
    if (others.some(v => !count(v, own))) return true
    const native = count(source, own)
    if (!native) return ideographs + words > 0
    if (lang === "ja") return words > native + ideographs
    if (lang === "ko") return ideographs + words > native
    return ideographs > 0 || words > native
  }
  if (others.length) return true
  if (lang !== "zh") return ideographs > words
  if (words > ideographs) return true
  if (words < 2) return false
  // A Chinese summary may precede several lines of English prose. Ignore
  // fenced commands, inline identifiers and display math in this check.
  let fence = ""
  const plain = source
    .split(/\r?\n/)
    .map(line => {
      const match = /^ {0,3}(\x60{3,}|~{3,})/.exec(line)
      if (match) {
        if (!fence) fence = match[1]
        else if (match[1].startsWith(fence) && !line.slice(match[0].length).trim()) fence = ""
        return ""
      }
      return fence ? "" : line.replace(/(\x60+).*?\1/g, " ")
    })
    .join("\n")
    .replace(/(?<!\\)(?:\$\$.*?(?<!\\)\$\$|\\\[.*?(?<!\\)\\\])/gs, "\n")
  return plain
    .split("\n")
    .some(line => /\p{Script=Latin}[ \t]+\p{Script=Latin}{2}/u.test(line) && count(line, latin) > count(line, han))
}
