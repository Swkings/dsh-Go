import { tr } from "./i18n"

const preference = "dsh-go.hardware-enter-sends"
export const isMac = /Mac|iPhone|iPad/.test(navigator.platform)
export const commandKey = isMac ? "⌘" : "Ctrl"

export function enterSends() {
  return localStorage.getItem(preference) !== "false"
}

export function enterHint() {
  return enterSends() ? tr("Shift + Enter 换行") : tr("{0} + Enter 发送", commandKey)
}

export function setEnterSends(enabled: boolean) {
  localStorage.setItem(preference, String(enabled))
  // The settings shortcut leaves both the chat and its editor mounted.
  for (const hint of document.querySelectorAll(".composer .enter-hint")) hint.textContent = enterHint()
}
