import { tr } from "./i18n"
import { button, modal } from "./ui"
import "./dshUIDetail.css"

export function expandDetail(title: string, build: () => HTMLElement) {
  const opener = button(tr("全屏查看"), undefined, "dsh-ui-expand")
  opener.setAttribute("aria-haspopup", "dialog")
  opener.onclick = () => {
    const card = opener.closest(".dsh-ui-card")
    if (!card?.isConnected) return
    const dialog = modal(title)
    dialog.className = "dsh-ui-detail"
    dialog.append(build())
    // The top layer supplies fullscreen layout, while ownership follows the message.
    card.append(dialog)
    dialog.addEventListener("close", () => {
      if (opener.isConnected && !opener.closest("[hidden],[inert]")) opener.focus({ preventScroll: true })
    })
    dialog.onkeydown = event => {
      if (event.key === "Escape") {
        event.preventDefault()
        dialog.close()
      }
    }
    dialog.showModal()
  }
  return opener
}
