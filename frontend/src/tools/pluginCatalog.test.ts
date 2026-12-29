import { expect, it } from "vitest"
import policy from "../../../market/policy.json"
import { catalog, catalogFor, categories, matches, tags, withdrawn, type Listing } from "./pluginCatalog"
import { newerVersion } from "./pluginVersion"

const source = import.meta.glob<Listing>("../../../market/plugins/*.json", { import: "default", eager: true })

it("目录与收录清单、分类和官方名单一致，候选与已撤回版本不可见", () => {
  const rows = Object.values(source)
  expect(rows.length).toBeGreaterThan(0)
  expect(catalog.size).toBe(rows.length)
  for (const row of rows) {
    const item = catalog.get(row.name)!
    expect(item.version).toBe(row.version)
    expect(item.official).toBe(policy.officialPackages.includes(item.name))
    expect(categories.has(item.category)).toBe(true)
    expect(item.tags).toEqual(row.tags ?? [])
    expect(item.tags.every(id => tags.has(id))).toBe(true)
    expect(withdrawn(item.name, item.version)).toBe(false)
  }
})

it("同名保留首个有效条目，撤回只匹配指定包和版本，缺少标签时仍可检索", () => {
  const first = catalog.get("@liustack/modsearch")!
  const removed = { ...first, name: "dsh-go-purge", version: "0.4.18" }
  const rows = catalogFor([removed, first, { ...first, version: "99.0.0" }])
  expect(rows.has(removed.name)).toBe(false)
  expect(rows.get(first.name)?.version).toBe(first.version)
  expect(withdrawn(removed.name, removed.version)).toBe(true)
  expect(withdrawn("unrelated", removed.version)).toBe(false)
  expect(withdrawn(removed.name, "0.4.180")).toBe(false)
  const replacement = { ...removed, version: "99.0.0", tags: undefined, keywords: undefined }
  expect(catalogFor([removed, replacement]).get(removed.name)?.tags).toEqual([])
})

it("每个词和每个标签均须命中，搜索中英文、包名、关键词和声明的分类标签", () => {
  const rows = [...catalog.values()]
  const pick = matches(rows, "  免费搜索 \tSEARCH  @LIUSTACK/modsearch  知识 ", new Set(["web-search"]))
  expect(pick.map(entry => entry.name)).toEqual(["@liustack/modsearch"])
  expect(matches(rows, "@liustack/modsearch 不存在", new Set())).toEqual([])
  expect(matches(pick, "", new Set(["web-search", "dev"]))).toEqual([])
})

it.each([
  ["1.10.0", "1.9.8", true],
  ["1.1.0", "1.1.0-rc.3", true],
  ["1.1.0-rc.10", "1.1.0-rc.2", true],
  ["1.1.0-a", "1.1.0-2", true],
  ["1.1.0-rc", "1.1.0", false],
  ["1.1.0+new", "1.1.0+old", false],
  ["1.1.0", "1.0.0-01", false],
  ["1.1.0", "latest", false],
  ["1.1.0", "^1.0.0", false],
  ["100000000000000000000.0.0", "99999999999999999999.0.0", true],
])("只对精确 SemVer 判断更新 %s / %s", (next, local, expected) => {
  expect(newerVersion(next, local)).toBe(expected)
})
