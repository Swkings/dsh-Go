import { tr } from "./i18n"
import { el } from "./ui"

export function readChatPreference(preference: string) {
  try {
    return localStorage.getItem(preference) !== "false"
  } catch {
    return true
  }
}

function save(preference: string, on: boolean) {
  try {
    localStorage.setItem(preference, String(on))
    return localStorage.getItem(preference) === String(on)
  } catch {
    return false
  }
}

export function chatPreference(
  dialog: HTMLDialogElement,
  preference: string,
  toggle: HTMLButtonElement,
  hint: string,
  failure: string,
  apply: (on: boolean) => void,
) {
  toggle.setAttribute("role", "switch")
  toggle.title = hint
  const state = el("small", "muted")
  state.setAttribute("aria-hidden", "true")
  toggle.append(state)
  const error = el("p", "problem")
  error.setAttribute("role", "alert")
  function reflect(on: boolean) {
    toggle.setAttribute("aria-checked", String(on))
    state.textContent = on ? tr("已开启") : tr("已停用")
  }
  reflect(readChatPreference(preference))
  toggle.onclick = () => {
    const on = toggle.getAttribute("aria-checked") !== "true"
    if (!save(preference, on)) {
      error.textContent = failure
      dialog.append(error)
      return
    }
    error.remove()
    reflect(on)
    apply(on)
  }
  return toggle
}
