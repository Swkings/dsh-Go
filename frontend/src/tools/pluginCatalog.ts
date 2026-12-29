import policy from "../../../market/policy.json"
import taxonomy from "../../../market/schema/taxonomy.json"
import { locale } from "../i18n"

type Label = { zh: string; en: string }
export interface Listing {
  name: string
  version: string
  title: Label
  summary: Label
  category: string
  tags?: string[]
  keywords?: string[]
  homepage?: string
}

const files = import.meta.glob<Listing>("../../../market/plugins/*.json", { import: "default", eager: true })
const blocked = new Map(Object.entries(policy.blockedVersions))
const official = new Set(policy.officialPackages)
export const categories = new Map(Object.entries(taxonomy.categories))
export const tags = new Map(Object.entries(taxonomy.tags))

export function withdrawn(name: string, version?: string) {
  return !!version && !!blocked.get(name)?.includes(version)
}

export function label(text: Label) {
  return locale() === "zh" ? text.zh : text.en
}

// Only the bundled listings and policy can supply a version or official badge.
// Community picks contain names, never a second copy of the package metadata.
export function catalogFor(rows: Listing[]) {
  const result = new Map<string, Entry>()
  for (const row of rows) {
    if (result.has(row.name) || withdrawn(row.name, row.version)) continue
    const category = categories.get(row.category)?.title
    const ids = (row.tags ?? []).filter(id => tags.has(id))
    const words = [
      row.name,
      row.version,
      row.title.zh,
      row.title.en,
      row.summary.zh,
      row.summary.en,
      row.category,
      category?.zh,
      category?.en,
      ...ids.flatMap(id => [id, tags.get(id)!.title.zh, tags.get(id)!.title.en]),
      ...(row.keywords ?? []),
    ]
    result.set(row.name, {
      ...row,
      tags: ids,
      official: official.has(row.name),
      words: words.join("\n").toLowerCase(),
    })
  }
  return result
}

export type Entry = Listing & { tags: string[]; official: boolean; words: string }
export const catalog = catalogFor(Object.values(files))

export function matches(entries: Entry[], query: string, selected: Set<string>) {
  const terms = query.trim().toLowerCase().split(/\s+/)
  const required = [...selected]
  return entries.filter(
    entry => terms.every(term => entry.words.includes(term)) && required.every(tag => entry.tags.includes(tag)),
  )
}
