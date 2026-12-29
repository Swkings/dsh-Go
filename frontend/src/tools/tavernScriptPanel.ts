import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { ScriptPanel, ScriptResult } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { requestID } from "../requestID"
import { button, el, notify } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"

type PanelView = {
  saved(): Promise<void>
  failed(error: unknown): void
  show(...nodes: HTMLElement[]): void
  status: HTMLElement
  render(result: ScriptResult, panel?: HTMLElement): void
}

export function openScriptPanel(
  dialog: HTMLDialogElement,
  card: string,
  chat: string,
  digest: string,
  title: string,
  view: PanelView,
) {
  // Close can arrive while the engine is still starting or rotating its receipt.
  const id = requestID()
  const lifetime = new AbortController()
  const { signal } = lifetime
  let changed = false

  const release = () => service.TavernCloseScriptPanel(id).catch(e => notify(tavernError(e)))
  function finish(released = false) {
    if (signal.aborted) return
    lifetime.abort()
    if (!released) void release()
    // Reopening the chat invalidates its current execution snapshot.
    if (changed) void view.saved()
  }
  dialog.addEventListener("close", () => finish(), { signal })
  document.addEventListener(
    "visibilitychange",
    () => {
      if (document.hidden) dialog.close()
    },
    { signal },
  )
  window.addEventListener("pagehide", () => dialog.close(), { signal })

  function draw(panel: ScriptPanel) {
    const controls = el("section", "tavern-script-entry")
    const buttons = row()
    const close = button(tr("关闭面板"), undefined, "tavern-script-panel-close")
    close.onclick = () => dialog.close()
    controls.append(
      el("strong", "", title),
      el("small", "muted", tr("脚本正在运行，仅响应已确认的按钮。")),
      buttons,
      close,
    )
    for (const { name } of panel.buttons ?? []) {
      const label = tr("助手按钮 · {0}", maskSecrets(name))
      const trigger = button(label, undefined, "tavern-script-panel-button")
      trigger.onclick = () => {
        if (!dialog.open || !dialog.contains(trigger)) return
        const cancel = button(tr("取消"))
        const confirm = button(tr("允许并运行一次"), undefined, "primary tavern-script-panel-confirm")
        view.status.textContent = ""
        view.show(
          el("strong", "", title),
          el("strong", "", label),
          el("p", "", tr("执行本次按钮回调，沿用面板内的状态。可能修改本分支的局部变量。")),
          row(cancel, confirm),
        )
        cancel.onclick = () => draw(panel)
        confirm.onclick = () => {
          if (!dialog.contains(confirm)) return
          void run(() => service.TavernPressScriptPanel(id, panel.receipt, name))
        }
        cancel.focus({ preventScroll: true })
      }
      buttons.append(trigger)
    }
    view.render(panel.result, controls)
  }

  async function run(call: () => Promise<ScriptPanel>) {
    if (signal.aborted || !dialog.open || document.hidden) return finish()
    view.show()
    view.status.textContent = tr("正在运行…")
    try {
      const panel = await call()
      if (signal.aborted || !dialog.open) {
        // A start can finish after an early close has already reached Go.
        await release()
        if (panel.result.changed) await view.saved()
        return
      }
      changed ||= panel.result.changed
      if (panel.buttons?.length) return draw(panel)
      finish(true)
      view.render(panel.result)
      view.status.append(" ", tr("没有可用的监听按钮，面板已关闭。"))
    } catch (error) {
      if (signal.aborted) return
      finish()
      view.failed(error)
    }
  }
  return run(() => service.TavernStartScriptPanel(card, chat, digest, id))
}
