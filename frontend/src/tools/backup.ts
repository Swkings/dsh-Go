import { translatedLabels, tr, locale } from "../i18n"
import { Events } from "@wailsio/runtime"
import { Archive } from "lucide"
import { api, subscribe } from "../api"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { el, errorText, modal } from "../ui"
import { action, card, row } from "./common"

interface Workspace {
  workspaceId: string
  title: string
  path: string
  sessionIds: string[]
}

interface Snapshot {
  id: string
  source: string
  title: string
  createdAt: number
  size: number
  throughSeq: number
}

interface Restore {
  requestId: string
  backupId: string
  host: string
  workspaceId: string
  sameHost: boolean
  sameDevice: boolean
  sessionId: string
  partialId: string
  attached: boolean
}

interface Catalog {
  backups: Snapshot[]
  restores: Restore[]
  host?: string
  target?: string
  canExport: boolean
  canImport: boolean
  saved?: number
  closeFailed?: boolean
  error?: string
  result?: Restore
}

const issues = translatedLabels({
  "backup/busy": "正在处理另一个备份请求，请稍后刷新。",
  "backup/unknown": "恢复结果未知。请在原设备上连接原目标主机查询，或直接在目标端核对。请勿重复导入。",
  "backup/record": "本机未能保存恢复结果，请记下对话 ID 并在目标端核对。",
  "backup/review": "这份备份已有恢复记录，请先刷新并核对。",
  IMPORT_INVALID_HISTORY: "主机拒绝了这份备份。对话历史无效，请重新备份后再恢复。",
  "backup/integrity": "备份完整性校验失败，操作已停止。",
  "backup/key-missing": "无法读取原加密密钥，已保留原备份。",
  "backup/storage": "无法读写本机备份，请检查剩余空间与目录权限。",
  "backup/wrong-peer": "设备或主机身份已变更，请连接原目标主机。",
  "backup/disconnected": "与 DSH Remote 的连接已断开。",
  "backup/too-large": "单条会话超过主机或 8 MiB 压缩大小限制。",
  "vault/unavailable": "系统安全存储不可用，请检查是否已解锁。",
})

function outcome(result: Restore) {
  if (result.partialId) return tr("对话 {0} 已创建，但历史可能不完整，请先核对。", maskSecrets(result.partialId))
  if (!result.sessionId) return issues["backup/unknown"]
  return tr(
    "已恢复对话 {0}{1}",
    maskSecrets(result.sessionId),
    result.attached ? "" : tr("，但未加入工作区。请在目标端查找，避免重复导入。"),
  )
}

export const backups: Tool = {
  id: "backups",
  get label() {
    return tr("对话备份")
  },
  icon: Archive,
  get group() {
    return tr("连接")
  },
  mount(root, ctx) {
    const source = el("div")
    const list = el("div", "tool-list")
    const status = el("p", "muted")
    status.setAttribute("role", "status")
    const problem = el("p", "problem")
    const refresh = action(tr("刷新"), () => run("list"))
    const cancel = action(tr("取消"), async () => {
      cancelled = true
      await request?.cancel()
    })
    cancel.hidden = true
    root.append(row(el("h2", "", tr("对话备份")), refresh), source, row(status, cancel), problem, list)
    const workspaces = new Map<string, Workspace>()
    const titles = new Map<string, string>()
    let workspaceID = ""
    let sessionID = ""
    let loaded = false
    let closed = false
    let committing = false
    let cancelled = false
    let request: ReturnType<typeof api.backup> | undefined
    let watcher: ReturnType<typeof api.watchCloud> | undefined
    let stop: (() => void) | undefined
    let prompt: HTMLDialogElement | undefined
    let catalog: Catalog
    let operation = ""

    function resetTarget() {
      prompt?.close()
      const old = watcher
      watcher = undefined
      if (old) void old.cancel()
      stop?.()
      stop = undefined
      loaded = false
      workspaces.clear()
      titles.clear()
      workspaceID = sessionID = ""
    }

    function offline(state: Catalog): Catalog {
      return {
        ...state,
        target: undefined,
        host: undefined,
        canImport: false,
        canExport: false,
        restores: state.restores.map(r => ({ ...r, sameHost: false, sameDevice: false })),
      }
    }

    function disconnected(message: string) {
      resetTarget()
      catalog = offline(catalog)
      render()
      // If the final catalog write failed, this may be the only copy of the
      // host-created session ID available for manual verification.
      if (catalog.error === "backup/record" && catalog.result) {
        status.textContent = outcome(catalog.result)
        problem.textContent = issues[catalog.error] + message
        return
      }
      if (!request) status.textContent = ""
      problem.textContent = message
    }

    async function watchTarget(target: string) {
      const active = (watcher = api.watchCloud(target))
      try {
        await active
      } catch {
        // A cancelled watcher belongs to the previous page or host.
      }
      if (closed || active !== watcher) return
      watcher = undefined
      disconnected(issues["backup/disconnected"])
    }

    const off = Events.On("backup:progress", ({ data }) => {
      if (operation === "export") status.textContent = tr("已加密保存 {0} 条对话…", data.saved)
      if (operation === "restore" && data.committing) {
        committing = true
        cancel.hidden = true
        status.textContent = tr("正在提交恢复请求…")
      }
    })

    async function run(command: string, args: Record<string, unknown> = {}) {
      if (request || closed) return
      const owner = watcher
      cancelled = committing = false
      source.inert = list.inert = refresh.disabled = true
      cancel.hidden = command !== "export" && command !== "restore"
      operation = command
      status.textContent =
        command === "export"
          ? tr("正在读取快照…")
          : command === "restore"
            ? tr("正在校验并上传…")
            : tr("正在读取…")
      problem.textContent = ""
      try {
        request = api.backup({ action: command, target: catalog?.target, ...args })
        const reply = await request
        if (closed) return
        let next = reply as unknown as Catalog
        if (owner && owner !== watcher && command !== "list") next = offline(next)
        if (command === "list" || catalog?.target !== next.target) resetTarget()
        catalog = next
        if (command === "list") problem.textContent = ""
        if (catalog.target && !watcher) void watchTarget(catalog.target)
        loadWorkspaces()
        render()
        status.textContent = ""
        if (catalog.saved !== undefined) {
          status.textContent = tr(
            "本次已保存 {0} 条备份。{1}",
            catalog.saved,
            catalog.closeFailed ? tr("主机未确认关闭导出，断线或闲置后会自动释放。") : "",
          )
        }
        if (catalog.result) status.textContent = outcome(catalog.result)
        if (catalog.error && catalog.error !== "backup/unknown")
          problem.textContent = issues[catalog.error] || catalog.error
      } catch (e) {
        if (closed) return
        const code = errorText(e)
        if (catalog?.target && (code === "backup/disconnected" || code === "backup/wrong-peer")) {
          disconnected(issues[code])
        }
        status.textContent = ""
        problem.textContent = cancelled
          ? tr("已请求取消。请刷新核对已保存的备份和待确认记录。")
          : issues[code] || code
      } finally {
        request = undefined
        operation = ""
        source.inert = list.inert = refresh.disabled = false
        cancel.hidden = true
      }
    }

    function loadWorkspaces() {
      if (stop || !(catalog.canExport || catalog.canImport)) return
      const owner = watcher
      if (catalog.canExport) {
        void api
          .sessions()
          .then(items => {
            if (closed || watcher !== owner) return
            for (const item of items) {
              if (!item.parentSessionId && item.origin !== "subagent" && !("blank" in item && item.blank))
                titles.set(item.sessionId, item.title || item.sessionId)
            }
            render()
          })
          .catch(e => {
            if (!closed && watcher === owner) ctx.notify(errorText(e))
          })
      }
      stop = subscribe(
        "workspace/follow",
        {},
        frame => {
          if (closed || watcher !== owner) return
          switch (frame.type) {
            case "baseline":
            case "replace":
              loaded = true
              workspaces.clear()
              for (const w of frame.value.items) workspaces.set(w.workspaceId, w)
              break
            case "upsert":
              workspaces.set(frame.workspace.workspaceId, frame.workspace)
              break
            case "remove":
              workspaces.delete(frame.workspaceId)
              break
            default:
              return
          }
          render()
        },
        message => {
          if (!closed && watcher === owner) {
            workspaces.clear()
            titles.clear()
            loaded = true
            render()
            problem.textContent = maskSecrets(message)
          }
        },
      )
    }

    function confirm(title: string, detail: string, command: string, args: Record<string, unknown>) {
      const target = catalog.target
      const dialog = (prompt = modal(title))
      const ok = action(
        tr("确定"),
        () => {
          if (!dialog.open) return
          dialog.close()
          if (command === "restore" && (!target || target !== catalog.target)) return
          if (command === "restore" && !workspaces.has(String(args.workspaceId))) {
            problem.textContent = tr("目标工作区已移除，请重新选择。")
            return
          }
          void run(command, { ...args, target, confirmed: true })
        },
        "danger",
      )
      dialog.addEventListener(
        "close",
        () => {
          if (prompt === dialog) prompt = undefined
        },
        { once: true },
      )
      dialog.append(
        el("p", "", detail),
        row(
          action(tr("取消"), () => dialog.close()),
          ok,
        ),
      )
      dialog.showModal()
    }

    function render() {
      const host = maskSecrets(catalog.host || "DSH Remote")
      const section = card(
        host,
        tr("快照加密保存在本机。恢复到现有工作区时会新建对话，不含附件、源码和会话关联。"),
      )
      source.replaceChildren(section)
      const workspace: Workspace | undefined = workspaces.get(workspaceID) || workspaces.values().next().value
      if (!catalog.target) section.append(el("p", "", tr("连接 DSH Remote 主机后可备份或恢复。")))
      else if (!catalog.canExport && !catalog.canImport)
        section.append(el("p", "", tr("此主机未提供会话备份与恢复能力。")))
      else if (!workspace)
        section.append(el("p", "", loaded ? tr("请先在主机创建工作区。") : tr("正在读取工作区…")))
      else {
        workspaceID = workspace.workspaceId
        const select = el("select")
        select.setAttribute("aria-label", tr("备份或恢复工作区"))
        for (const w of workspaces.values()) select.add(new Option(maskSecrets(w.title || w.path), w.workspaceId))
        select.value = workspaceID
        select.onchange = () => {
          workspaceID = select.value
          sessionID = ""
          render()
        }
        const actions = row(select)
        section.append(actions)
        if (catalog.canExport) {
          const sessions = el("select")
          sessions.setAttribute("aria-label", tr("备份范围"))
          sessions.add(new Option(tr("整个工作区"), ""))
          const names = new Map<string, string>()
          for (const id of workspace.sessionIds || []) {
            const title = titles.get(id)
            if (!title) continue
            names.set(id, title)
            sessions.add(new Option(maskSecrets(title), id))
          }
          if (!names.has(sessionID)) sessionID = ""
          sessions.value = sessionID
          sessions.onchange = () => {
            sessionID = sessions.value
          }
          actions.append(
            sessions,
            action(
              tr("备份到本机"),
              () =>
                run("export", {
                  workspaceId: workspaceID,
                  sessionId: sessionID,
                  titles: Object.fromEntries(names),
                }),
              "primary",
            ),
          )
        }
      }

      list.replaceChildren()
      const pending = catalog.restores.filter(r => !r.sessionId)
      for (const r of pending) {
        const box = card(tr("待核对 · {0}", maskSecrets(r.host)), outcome(r))
        const buttons = row(
          action(tr("已人工核对"), () =>
            confirm(
              tr("清除待核对标记？"),
              tr("先确认目标端是否已有这条对话。清除后再次恢复可能产生副本。"),
              "forget",
              {
                requestId: r.requestId,
              },
            ),
          ),
        )
        if (r.sameDevice && catalog.canImport) {
          buttons.prepend(action(tr("查询原请求"), () => run("check", { requestId: r.requestId }), "primary"))
        }
        box.append(buttons)
        list.append(box)
      }
      list.append(el("h3", "", tr("本机备份 · {0}", catalog.backups.length)))
      if (!catalog.backups.length) list.append(el("p", "muted", tr("还没有保存对话。")))
      for (const b of catalog.backups) {
        const title = maskSecrets(b.title)
        const info = [
          maskSecrets(b.source),
          new Date(b.createdAt).toLocaleString(locale()),
          Math.ceil(b.size / 1024) + " KiB",
        ]
        const box = card(title, info.join(" · "))
        const buttons = row()
        const history = catalog.restores.filter(r => r.backupId === b.id)
        const recent = history[0]
        if (recent?.sessionId) box.append(el("p", "", maskSecrets(recent.host) + " · " + outcome(recent)))
        if (workspace && catalog.canImport && !history.some(r => r.sameHost && !r.sessionId)) {
          const previous = history.find(r => r.sameHost && r.workspaceId === workspace.workspaceId)
          const warning = previous ? tr("已恢复过一次，继续将创建另一个副本。") : tr("将新建对话，不覆盖原记录。")
          buttons.append(
            action(tr("恢复"), () =>
              confirm(
                tr("恢复对话？"),
                tr(
                  "将「{0}」恢复到「{1} / {2}」。{3}",
                  title,
                  host,
                  maskSecrets(workspace.title || workspace.path),
                  warning,
                ),
                "restore",
                { id: b.id, workspaceId: workspace.workspaceId, previous: previous?.requestId },
              ),
            ),
          )
        }
        if (recent?.sameHost && recent.sessionId)
          buttons.append(action(tr("打开新对话"), () => ctx.openSession(recent.sessionId)))
        buttons.append(
          action(
            tr("删除"),
            () =>
              confirm(
                tr("删除本机备份？"),
                tr("将移除「{0}」的本机快照及恢复记录，主机上的对话不受影响。", title),
                "delete",
                { id: b.id },
              ),
            "danger",
          ),
        )
        box.append(buttons)
        list.append(box)
      }
    }

    void run("list")
    return () => {
      closed = true
      resetTarget()
      off()
      if (request && !committing) void request.cancel()
    }
  },
}
