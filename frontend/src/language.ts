import { Languages } from "lucide"
import { applyLanguage, languagePreference, languages, locale, tr } from "./i18n"
import { button, el, errorText, iconButton, modal, notify } from "./ui"

export function languageSwitch(refresh: () => void) {
  const toggle = iconButton(tr("语言"), Languages)
  toggle.dataset.language = ""
  toggle.onclick = () => {
    const dialog = modal(tr("语言"))
    const choice = languagePreference()
    const options = el("div", "language-options")
    for (const [code, label] of Object.entries({ "": tr("跟随系统"), ...languages })) {
      const entry = button(label)
      entry.dataset.locale = code
      entry.lang = code || locale()
      entry.setAttribute("aria-pressed", String(code === choice))
      entry.onclick = async () => {
        const old = locale()
        dialog.inert = true
        try {
          await applyLanguage(code)
          dialog.close()
          if (locale() !== old) refresh()
        } catch (error) {
          dialog.inert = false
          notify(errorText(error))
        }
      }
      options.append(entry)
    }
    dialog.append(options, el("p", "muted", tr("切换语言后，当前工具会重新打开。请先保存改动。")))
    dialog.showModal()
  }
  return toggle
}
