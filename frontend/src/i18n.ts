export const languages = {
  zh: "简体中文",
  en: "English",
  ja: "日本語",
  es: "Español",
  ko: "한국어",
  ru: "Русский",
}
type Language = keyof typeof languages
type Catalog = typeof import("./locales/en.json")
const files = import.meta.glob<Catalog>("./locales/*.json", { import: "default" })
const preference = "dsh-go.language"
let current: Language = "zh"
let messages: Catalog | undefined

export function locale() {
  return current
}

export function resolveLanguage(choice: string, system: readonly string[]): Language {
  for (const tag of [choice, ...system]) {
    const lang = tag.toLowerCase().split(/[-_]/)[0]
    if (Object.hasOwn(languages, lang)) return lang as Language
  }
  return system.length ? "en" : "zh"
}

export function languagePreference() {
  return localStorage.getItem(preference) || ""
}

export async function applyLanguage(choice = languagePreference()) {
  const lang = resolveLanguage(choice, navigator.languages)
  const catalog = lang === "zh" ? undefined : await files["./locales/" + lang + ".json"]()
  if (choice) localStorage.setItem(preference, choice)
  else localStorage.removeItem(preference)
  messages = catalog
  current = lang
  document.documentElement.lang = lang === "zh" ? "zh-CN" : lang
  document.dispatchEvent(new Event("dsh:language"))
}

export function tr(key: keyof Catalog, ...args: unknown[]) {
  const text = messages?.[key] ?? key
  return text.replace(/\{(\d+)\}/g, (_, index) => String(args[index]))
}

// Module-level lookups (host status codes, errors) must follow later language changes.
export function translatedLabels(source: Record<string, keyof Catalog>) {
  const entries: Record<string, string> = Object.create(null)
  for (const [code, key] of Object.entries(source)) {
    Object.defineProperty(entries, code, { enumerable: true, get: () => tr(key) })
  }
  return entries
}
