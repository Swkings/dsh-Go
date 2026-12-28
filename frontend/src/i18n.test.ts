// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { applyLanguage, languagePreference, languages, locale, resolveLanguage, tr } from "./i18n"
import { languageSwitch } from "./language"

it("chooses the first supported language and preserves the original system fallbacks", () => {
  expect(resolveLanguage("ko-KR", ["en"])).toBe("ko")
  expect(resolveLanguage("", ["de-DE", "es-AR", "ja"])).toBe("es")
  expect(resolveLanguage("it", ["zh_Hant"])).toBe("zh")
  expect(resolveLanguage("", ["fr"])).toBe("en")
  expect(resolveLanguage("", [])).toBe("zh")
})

it("keeps each translation key unique before JSON parsing", async () => {
  const files = import.meta.glob<string>("./locales/*.json", { query: "?raw", import: "default" })
  for (const [path, read] of Object.entries(files)) {
    const raw = await read()
    const keys = raw.match(/^\s*"(?:\\.|[^"\\])*"\s*:/gm)
    expect(keys?.length, path).toEqual(Object.keys(JSON.parse(raw)).length)
  }
})

it("ships complete catalogs with the same placeholders, including Tavern macros", async () => {
  const files = import.meta.glob<Record<string, string>>("./locales/*.json", { import: "default" })
  const english = await files["./locales/en.json"]()
  const placeholders = (text: string) =>
    text
      .match(/\{\d+\}|\{\{\w+\}\}/g)
      ?.sort()
      .join(",") || ""
  for (const code of Object.keys(languages).filter(code => code !== "zh")) {
    const messages = await files["./locales/" + code + ".json"]()
    expect(Object.keys(messages).sort()).toEqual(Object.keys(english).sort())
    const invalid = Object.entries(messages).filter(
      ([key, text]) => !text.trim() || placeholders(text) !== placeholders(key),
    )
    expect(invalid.map(([k]) => k).slice(0, 5), code).toEqual([])
  }
})

it("switches in place and keeps interpolated host data literal", async () => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.dispatchEvent(new Event("close"))
  }
  const refresh = vi.fn()
  languageSwitch(refresh).click()
  document.querySelector<HTMLButtonElement>('[data-locale="en"]')!.click()
  await vi.waitFor(() => expect(refresh).toHaveBeenCalledOnce())
  expect(document.documentElement.lang).toBe("en")
  expect(languagePreference()).toBe("en")
  const data = "所有工具 {1} $& <a>"
  expect(tr("主机已保存 {0}（{1} 字节）。", data, 42)).toBe("Host saved " + data + " (42 bytes).")
  await applyLanguage("zh")
  expect(locale()).toBe("zh")
  expect(tr("移除 {0}", data)).toBe("移除 " + data)
})
