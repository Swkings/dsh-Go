import { tr } from "../i18n"
import { importDialog, type Limits } from "./import"
import { cloudUpload, uploadTarget, type UploadTarget } from "./cloudUpload"
import { exportSession } from "./archive"
import { Folder, FolderOpen } from "lucide"
import { api, rpc, subscribe, type Session } from "../api"
import type { Tool } from "../shell"
import { button, el, errorText, modal } from "../ui"
import { action, card, confirmAction, field, rename, row } from "./common"

interface Workspace {
  workspaceId: string
  path: string
  title: string
  sessionIds: string[]
}
interface Level {
  path: string
  crumbs: { name: string; path: string }[]
  entries: { name: string; path: string; hidden: boolean }[]
  canCreateDirectory: boolean
  truncated: boolean
}

function directoryPicker() {
  const dialog = modal(tr("添加工作区"))
  const path = field(tr("主机上的绝对路径"))
  const items = el("div", "tool-list")
  const breadcrumbs = el("div", "tool-row")
  const problem = el("p", "problem")
  const hidden = el("input")
  hidden.type = "checkbox"
  const show = el("label")
  show.append(hidden, tr(" 显示隐藏文件夹"))
  let current = 0
  const add = action(
    tr("添加"),
    async () => {
      try {
        await rpc("workspace/create", { request: { path: path.value.trim() } })
        dialog.close()
      } catch (e) {
        problem.textContent = errorText(e)
      }
    },
    "primary",
  )
  const mkdir = action(tr("新建文件夹"), () =>
    rename(tr("新建文件夹"), "", async name => {
      await browse(await rpc("directoryPicker/createDirectory", { path: path.value, name }))
    }),
  )
  function resetListing() {
    problem.textContent = ""
    mkdir.hidden = true
    add.disabled = !path.value.trim()
    breadcrumbs.replaceChildren()
    items.replaceChildren()
    hidden.onchange = null
  }
  path.oninput = () => {
    // The user can enter a path while the host is still listing its default.
    current++
    resetListing()
  }
  async function browse(target?: string) {
    const request = ++current
    if (target !== undefined) path.value = target
    resetListing()
    try {
      const level = await rpc<Level>("directoryPicker/list", target ? { path: target } : {})
      if (request !== current) return
      path.value = level.path
      add.disabled = false
      mkdir.hidden = !level.canCreateDirectory
      breadcrumbs.replaceChildren(...level.crumbs.map(c => action(c.name, () => browse(c.path))))
      const render = () => {
        items.replaceChildren()
        for (const folder of level.entries) {
          if (folder.hidden && !hidden.checked) continue
          const b = button(folder.name, Folder, "file-row")
          b.onclick = () => browse(folder.path)
          items.append(b)
        }
        if (level.truncated) items.append(el("p", "muted", tr("目录仅显示部分内容，可输入完整路径。")))
      }
      hidden.onchange = render
      render()
    } catch (e) {
      if (request === current) problem.textContent = errorText(e)
    }
  }
  dialog.append(
    row(
      path,
      action(tr("前往"), () => browse(path.value)),
    ),
    breadcrumbs,
    show,
    problem,
    items,
    row(mkdir, add),
  )
  dialog.showModal()
  void browse()
}

export const workspaces: Tool = {
  id: "workspaces",
  get label() {
    return tr("工作区")
  },
  icon: FolderOpen,
  get group() {
    return tr("开发")
  },
  requiresConnection: true,
  mount(root, ctx) {
    const list = el("div", "tool-list")
    const other = card(tr("会话管理"))
    const notice = el("p", "muted", tr("正在同步工作区…"))
    root.append(
      row(el("h2", "", tr("工作区")), action(tr("添加文件夹"), directoryPicker, "primary")),
      notice,
      list,
      other,
    )
    const spaces = new Map<string, Workspace>()
    let archived: string[] = []
    let pinned: string[] = []
    let sessions: Session[] = []
    let loaded = false
    let limits: Limits | null = null
    let upload: UploadTarget | null = null
    const page = new AbortController()
    function sessionRow(id: string) {
      const session = sessions.find(s => s.sessionId === id)
      const label = session?.title || session?.cwd || id
      const buttons = row(action(label, () => ctx.openSession(id)))
      const request = { sessionId: id }
      if (archived.includes(id)) {
        buttons.append(action(tr("取消归档"), () => rpc("workspace/unarchiveSession", { request })))
      } else {
        const pin = pinned.includes(id)
        buttons.append(
          action(pin ? tr("取消置顶") : tr("置顶"), () =>
            rpc(pin ? "workspace/unpinSession" : "workspace/pinSession", { request }),
          ),
          action(tr("归档"), () =>
            confirmAction(tr("归档会话？"), tr("仅归档空闲会话，保留所有历史记录。"), () =>
              rpc("workspace/archiveSession", { request: { ...request, stopActivity: false } }),
            ),
          ),
        )
      }
      if (import.meta.env.MODE !== "ohos" && !ctx.connectedCloud)
        buttons.append(action(tr("导出日志"), () => exportSession(id)))
      if (upload && !upload.signal.aborted && !archived.includes(id))
        buttons.append(cloudUpload(upload, id, label))
      return buttons
    }
    function render() {
      notice.textContent = spaces.size ? "" : tr("选择主机上的文件夹来组织对话。")
      list.replaceChildren()
      const grouped = new Set<string>()
      for (const { workspaceId, title, path, sessionIds } of spaces.values()) {
        const section = card(title, path)
        section.append(
          row(
            action(tr("新对话"), async () => ctx.openSession(await api.create("", workspaceId)), "primary"),
            action(tr("重命名"), () =>
              rename(tr("工作区名称"), title, name =>
                rpc("workspace/rename", { request: { workspaceId, title: name } }),
              ),
            ),
            action(
              tr("移除"),
              () =>
                confirmAction(tr("移除工作区？"), tr("保留主机文件夹和会话，只移除分组。"), () =>
                  rpc("workspace/delete", { request: { workspaceId } }),
                ),
              "danger",
            ),
          ),
        )
        if (limits)
          section.lastElementChild!.append(action(tr("导入历史"), () => importDialog(workspaceId, title, limits!)))
        for (const id of sessionIds) {
          grouped.add(id)
          if (!archived.includes(id)) section.append(sessionRow(id))
        }
        list.append(section)
      }
      other.replaceChildren()
      const loose = sessions.filter(s => !grouped.has(s.sessionId) && !archived.includes(s.sessionId))
      for (const [title, ids] of [
        [tr("已置顶"), pinned],
        [tr("未分组"), loose.map(s => s.sessionId)],
        [tr("已归档"), archived],
      ] as const) {
        if (!ids.length) continue
        const section = el("details")
        section.append(el("summary", "", title + " · " + ids.length))
        section.ontoggle = () => {
          if (section.open && section.childElementCount === 1) section.append(...ids.map(sessionRow))
        }
        other.append(section)
      }
      other.hidden = !other.childElementCount
    }
    if (ctx.connectedCloud) {
      void uploadTarget(page.signal)
        .then(target => {
          upload = target
          if (target && loaded) render()
        })
        .catch(e => ctx.notify(errorText(e)))
    } else if (import.meta.env.MODE !== "ohos") {
      void rpc<Limits | null>("deepseekChatImport/limits")
        .then(result => {
          limits = result
          if (loaded) render()
        })
        .catch(e => ctx.notify(errorText(e)))
    }
    void api
      .sessions()
      .then(rows => {
        sessions = rows
        if (loaded) render()
      })
      .catch(e => ctx.notify(errorText(e)))
    const stop = subscribe(
      "workspace/follow",
      {},
      frame => {
        switch (frame.type) {
          case "baseline":
          case "replace":
            loaded = true
            spaces.clear()
            for (const w of frame.value.items) spaces.set(w.workspaceId, w)
            archived = frame.value.archivedSessionIds ?? []
            pinned = frame.value.pinnedSessionIds ?? []
            break
          case "upsert":
            spaces.set(frame.workspace.workspaceId, frame.workspace)
            break
          case "remove":
            spaces.delete(frame.workspaceId)
            break
          case "pinned":
            pinned = frame.pinnedSessionIds
            break
          case "archived":
            archived = frame.archivedSessionIds
            break
          case "order":
            for (const id of frame.workspaceIds) {
              const w = spaces.get(id)
              if (w) {
                spaces.delete(id)
                spaces.set(id, w)
              }
            }
            break
        }
        render()
      },
      message => {
        notice.textContent = message
      },
    )
    return () => {
      page.abort()
      stop()
    }
  },
}

export { files } from "./workspaceFiles"
