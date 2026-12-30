import { tr } from "../i18n"
import { importDialog, type Limits } from "./import"
import { cloudUpload, uploadTarget, type UploadTarget } from "./cloudUpload"
import { exportSession } from "./archive"
import { Folder, FolderOpen } from "lucide"
import { api, rpc, type Session } from "../api"
import { showPullRequest } from "./pullRequest"
import { maskSecrets } from "../privacy"
import type { Tool, ToolContext } from "../shell"
import type { Workspace } from "../workspaceFeed"
import { displayFolder, emptyLayout, workspaceSections, workspaceTitle } from "../workspaceOrganization"
import { workspaceControls } from "./workspaceGroups"
import { showWorkspaceImport } from "./workspaceImport"
import { button, el, errorText, modal } from "../ui"
import { action, card, confirmAction, field, rename, row } from "./common"

interface Level {
  path: string
  crumbs: { name: string; path: string }[]
  entries: { name: string; path: string; hidden: boolean }[]
  canCreateDirectory: boolean
  truncated: boolean
}

function directoryPicker({ workspaces, workspacePicker }: ToolContext, signal: AbortSignal) {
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
        const folder = path.value.trim()
        const result = await rpc<{ workspace: Workspace }>("workspace/create", { request: { path: folder } })
        if (signal.aborted || !dialog.open) return
        const w = result?.workspace
        if (!w?.workspaceId || !w.path || !Array.isArray(w.sessionIds)) {
          problem.textContent = tr("主机未确认工作区，请先核对列表。")
          return
        }
        workspaces.registered(w)
        workspacePicker?.added(w.workspaceId, folder)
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
    if (signal.aborted || !dialog.open) return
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
  const recent = row()
  for (const dir of workspacePicker?.layout.recent ?? []) {
    if (!recent.childElementCount) recent.append(el("small", "muted", tr("最近目录")))
    recent.append(action(displayFolder(dir, !!workspacePicker?.localMobile), () => browse(dir)))
  }
  recent.hidden = !recent.childElementCount
  dialog.append(
    recent,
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
  const close = () => dialog.close()
  signal.addEventListener("abort", close, { once: true })
  dialog.addEventListener("close", () => signal.removeEventListener("abort", close))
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
    const page = new AbortController()
    const { workspaces, workspacePicker } = ctx
    const add = action(tr("添加文件夹"), () => directoryPicker(ctx, page.signal), "primary")
    const restore = button(tr("导入旧版置顶与分组"))
    restore.hidden = true
    restore.onclick = () => {
      if (workspacePicker?.importScope) showWorkspaceImport(workspacePicker, page.signal)
    }
    root.append(row(el("h2", "", tr("工作区")), add, restore), notice, list, other)
    const { archive } = workspaces
    let sessions: Session[] = []
    let limits: Limits | null = null
    let upload: UploadTarget | null = null
    function sessionRow(id: string) {
      const { archived } = workspaces
      const session = sessions.find(s => s.sessionId === id)
      const label = maskSecrets(session?.title || session?.cwd || id)
      const buttons = row()
      const request = { sessionId: id }
      if (archived.includes(id)) {
        buttons.append(
          session && archive
            ? action(label, () => archive.confirm(id, label, ctx.openSession))
            : el("span", "", label),
        )
        if (archive) buttons.append(action(tr("取消归档"), () => archive.restore(id, () => !page.signal.aborted)))
      } else {
        const pin = archive?.pins.action([id])
        buttons.append(
          action(label, () => ctx.openSession(id)),
          action("GitHub PR", () => showPullRequest(id, page.signal)),
        )
        if (pin)
          buttons.append(
            action(pin.label, async () => {
              const message = await pin.run(() => !page.signal.aborted)
              if (message) ctx.notify(message)
            }),
          )
        buttons.append(
          action(tr("归档"), () =>
            confirmAction(tr("归档会话？"), tr("仅归档空闲会话，保留所有历史记录。"), () =>
              rpc("workspace/archiveSession", { request: { ...request, stopActivity: false } }),
            ),
          ),
        )
      }
      if (!ctx.connectedCloud) buttons.append(action(tr("导出日志"), () => exportSession(id)))
      if (upload && !upload.signal.aborted && !archived.includes(id))
        buttons.append(cloudUpload(upload, id, label))
      return buttons
    }
    function render() {
      const { spaces, pinned, archived, error } = workspaces
      restore.hidden = !workspacePicker?.importScope || !spaces.size || !!error
      notice.textContent = error || (spaces.size ? "" : tr("选择主机上的文件夹来组织对话。"))
      list.replaceChildren()
      const grouped = new Set<string>()
      const layout = workspacePicker?.layout ?? emptyLayout()
      for (const block of workspaceSections(spaces, layout)) {
        if (block.title) list.append(el("h3", "", block.title))
        for (const workspace of block.items) {
          const { workspaceId, title, path, sessionIds } = workspace
          const section = card(
            maskSecrets(workspaceTitle(workspace)),
            maskSecrets(displayFolder(path, ctx.connectedMobile)),
          )
          section.append(
            row(
              action(
                tr("新对话"),
                async () => {
                  const id = await api.create("", workspaceId)
                  if (page.signal.aborted) return
                  workspacePicker?.select(workspaceId)
                  ctx.openSession(id)
                },
                "primary",
              ),
              ...(workspacePicker ? workspaceControls(workspacePicker, workspaceId, page.signal) : []),
              action(tr("重命名"), () =>
                rename(tr("工作区名称"), title, name =>
                  rpc("workspace/rename", { request: { workspaceId, title: name } }),
                ),
              ),
              action(
                tr("移除"),
                () =>
                  confirmAction(tr("移除工作区？"), tr("保留主机文件夹和会话，只移除分组。"), async () => {
                    if (page.signal.aborted) return
                    const result = await rpc<{ deleted: boolean }>("workspace/delete", {
                      request: { workspaceId },
                    })
                    if (!result?.deleted) throw new Error(tr("主机未确认工作区，请先核对列表。"))
                    if (!page.signal.aborted) workspaces.unregistered(workspaceId)
                  }),
                "danger",
              ),
            ),
          )
          if (limits)
            section.lastElementChild!.append(
              action(tr("导入历史"), () => importDialog(workspaceId, title, limits!)),
            )
          for (const id of sessionIds) {
            grouped.add(id)
            if (!archived.includes(id)) section.append(sessionRow(id))
          }
          list.append(section)
        }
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
          if (target && workspaces.loaded) render()
        })
        .catch(e => ctx.notify(errorText(e)))
    } else if (import.meta.env.MODE !== "ohos") {
      void rpc<Limits | null>("deepseekChatImport/limits")
        .then(result => {
          limits = result
          if (workspaces.loaded) render()
        })
        .catch(e => ctx.notify(errorText(e)))
    }
    void api
      .sessions()
      .then(rows => {
        sessions = rows
        if (workspaces.loaded) render()
      })
      .catch(e => ctx.notify(errorText(e)))
    if (workspacePicker) workspacePicker.onLayoutChanged = render
    const stop = workspaces.watch(render)
    return () => {
      page.abort()
      if (workspacePicker) workspacePicker.onLayoutChanged = undefined
      stop()
    }
  },
}

export { files } from "./workspaceFiles"
