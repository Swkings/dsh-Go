import {
  ReadNativePanel,
  ReadNativePanels,
  ReadSessionPanel,
  ReadSessionPanels,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { NativePanel } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api } from "../api"
import { disposeCards } from "../dshUI"
import { pluginView } from "../dshUIPlugin"
import { locale, tr, translatedLabels } from "../i18n"
import { button, el, modal } from "../ui"
import { card, row } from "./common"
import { mountNativePanelCopy } from "./nativePanelCopy"
import "./nativePanels.css"

const errors = translatedLabels({
  "panels/unavailable": "无法读取插件面板，请稍后刷新。",
  "panels/unsupported": "此连接未提供原生面板。请使用主机所有者直连，并确认主机已启用插件桥。",
  "panels/denied": "主机拒绝读取插件面板。",
  "panels/unsupported-view": "此面板没有可显示的只读内容。",
  "panels/stale": "面板已变更，请刷新列表后重新打开。",
  "dsh/disconnected": "连接已更换，请重新打开「插件」。",
})

export function mountNativePanels(root: HTMLElement, search: HTMLInputElement, session?: { id: string; scope: string }) {
  let connection: string | undefined
  let items: NativePanel[] | undefined
  let directory: ReturnType<typeof ReadNativePanels> | undefined
  let dialog: HTMLDialogElement | undefined
  let loading = false
  let closed = false

  function problem(error: unknown) {
    const code = error instanceof Error ? error.message : String(error)
    if (session && code === "dsh/disconnected") return el("p", "problem", tr("对话连接已变更，请重新打开面板。"))
    return el("p", "problem", errors[code] ?? errors["panels/unavailable"])
  }

  function show(item: NativePanel) {
    if (closed || dialog?.open || !items?.includes(item)) return
    const active = (dialog = modal(session ? tr("当前对话") + " · " + item.title : item.title))
    active.classList.add("native-panel")
    const refresh = button(tr("刷新"))
    const body = el("div")
    body.setAttribute("aria-live", "polite")
    active.append(
      row(el("strong", "", item.package), refresh),
      el("p", "", tr("只读快照。刷新时会重新向主机请求面板内容。")),
      body,
    )
    let pending: ReturnType<typeof ReadNativePanel> | undefined
    let clearCopy: (() => void) | undefined
    active.addEventListener("close", () => {
      if (pending) void pending.cancel()
      clearCopy?.()
      disposeCards(body)
      body.replaceChildren()
    })

    async function read() {
      if (closed || !active.open || refresh.disabled) return
      refresh.disabled = true
      clearCopy?.()
      clearCopy = undefined
      disposeCards(body)
      body.replaceChildren(el("p", "muted", tr("正在读取…")))
      try {
        if (session) {
          pending = ReadSessionPanel(session.id, session.scope, locale(), item.revision)
        } else {
          const key = await api.promptConnection()
          if (closed || !active.open) return
          if (connection !== key) throw new Error("dsh/disconnected")
          pending = ReadNativePanel(key, locale(), item.revision)
        }
        const result = await pending
        if (closed || !active.open) return
        const view = pluginView(result.view, "panel")
        if (!view) throw new Error("panels/unsupported-view")
        body.replaceChildren(view)
        if (!session && connection && result.copyAction) {
          clearCopy = mountNativePanelCopy(body, refresh, connection, item, result.copyAction, () => {
            items = undefined
            active.close()
            root.replaceChildren(problem("dsh/disconnected"))
          })
        }
      } catch (error) {
        if (closed || !active.open) return
        const code = error instanceof Error ? error.message : String(error)
        if (code === "panels/stale" || code === "dsh/disconnected" || code === "panels/denied") {
          items = undefined
          pending = undefined
          active.close()
          root.replaceChildren(problem(error))
        } else body.replaceChildren(problem(error))
      } finally {
        pending = undefined
        refresh.disabled = false
      }
    }

    active.showModal()
    refresh.onclick = read
    void read()
  }

  function filter() {
    if (!items || closed) return
    const query = search.value.trim().toLowerCase()
    root.replaceChildren()
    for (const item of items) {
      if (!item.title.toLowerCase().includes(query) && !item.package.toLowerCase().includes(query)) continue
      const panel = card(item.title, item.package)
      const open = button(tr("查看面板"))
      open.onclick = () => show(item)
      panel.append(open)
      root.append(panel)
    }
    if (!root.childElementCount) {
      const empty = session ? tr("此对话没有可用的面板。可在「插件」中查看全局面板。") : tr("此主机没有可用的全局面板。")
      root.append(el("p", "muted", items.length ? tr("没有匹配的插件") : empty))
    }
  }

  async function refresh() {
    if (closed || loading || dialog?.open) return
    loading = true
    items = undefined
    root.replaceChildren(el("p", "muted", tr("正在读取插件…")))
    try {
      if (session) {
        directory = ReadSessionPanels(session.id, session.scope, locale())
      } else {
        const key = await api.promptConnection()
        if (closed) return
        if (connection !== undefined && key !== connection) throw new Error("dsh/disconnected")
        connection = key
        directory = ReadNativePanels(key, locale())
      }
      const result = await directory
      if (closed) return
      items = result.items ?? []
      filter()
    } catch (error) {
      if (!closed) root.replaceChildren(problem(error))
    } finally {
      loading = false
      directory = undefined
    }
  }

  void refresh()
  return {
    filter,
    refresh,
    close() {
      closed = true
      if (directory) void directory.cancel()
      dialog?.close()
      root.replaceChildren()
    },
  }
}
