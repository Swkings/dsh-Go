import { tr } from "../i18n"
import { SquareTerminal } from "lucide"
import { api, rpc } from "../api"
import { requestID } from "../requestID"
import type { Tool } from "../shell"
import { el, errorText, modal, notify } from "../ui"
import { maskSecrets } from "../privacy"
import { action, confirmAction, rename, row, sessionSelect } from "./common"
import { openTerminal, type Environment, type Info } from "./terminalScreen"

export { splitInput } from "./terminalScreen"

interface Shell {
  path: string
  name: string
}

interface Host {
  connection: string
  cwd?: string
}

function hostError(error: unknown) {
  const code = errorText(error)
  if (code.includes("terminal/limit-reached")) return tr("主机终端数量已达上限，请先结束一个进程。")
  return tr("主机终端不可用，请检查连接和工作目录。")
}

export function hostTerminalButton(heading: HTMLElement, agent?: { cwd?: string }) {
  let closed = false
  let dialog: HTMLDialogElement | undefined
  async function probe() {
    const connection = await api.promptConnection()
    if (closed) return
    const result = await rpc("hostTerminal/capabilities", { connection, localOnly: !!agent })
    if (closed || result?.hostTerminal !== true) return
    heading.append(
      action(tr("主机终端"), () => {
        if (closed || dialog?.open) return
        const panel = modal(tr("主机终端"))
        dialog = panel
        panel.classList.add("host-terminal", "tool-page")
        panel.showModal()
        const stop = terminals(panel, notify, undefined, { connection, cwd: agent?.cwd })
        panel.addEventListener("close", stop, { once: true })
      }),
    )
  }
  // Hosts without this optional bridge keep the session terminal.
  void probe().catch(() => {})
  return () => {
    closed = true
    dialog?.close()
  }
}

export const terminal: Tool = {
  id: "terminal",
  get label() {
    return tr("交互终端")
  },
  icon: SquareTerminal,
  get group() {
    return tr("开发")
  },
  requiresConnection: true,
  mount: (root, ctx) => terminals(root, ctx.notify, ctx.sessionID),
}

function terminals(root: HTMLElement, report: (message: string) => void, sessionID?: string, host?: Host) {
  let sessionId = ""
  let detach: (() => void) | undefined
  let generation = 0
  let closed = false
  const controls = el("div", "tool-row")
  const screen = el("div")
  const status = el("p", "muted", tr("正在连接…"))
  const folder = el("p", "muted")
  if (host) root.append(folder)
  root.append(controls, status, screen)

  function clear() {
    generation++
    detach?.()
    detach = undefined
    screen.replaceChildren()
  }
  function active() {
    return !closed && root.isConnected && (!host || (root as HTMLDialogElement).open)
  }
  async function open(id: string, env: Environment) {
    clear()
    if (!id) return
    const current = generation
    const owner = host ? { connection: host.connection } : { agentId: sessionId }
    const live = () => active() && current === generation
    const dispose = await openTerminal(screen, status, owner, id, env, live)
    if (live()) detach = dispose
    else dispose?.()
  }

  async function refresh(selected = "") {
    if (!active()) return
    clear()
    controls.replaceChildren()
    if (!sessionId && !host) return
    const current = generation
    const agentId = sessionId
    function call<T>(op: string, args: Record<string, unknown> = {}) {
      if (host) {
        return rpc<T>("hostTerminal/" + op, { connection: host.connection, ...args }).catch(error => {
          throw new Error(hostError(error))
        })
      }
      const owner = op === "list" ? { sessionId: agentId } : { agentId }
      return rpc<T>("terminal/" + op, { ...owner, ...args })
    }
    const [entries, shells, env] = await Promise.all([
      call<Info[]>("list"),
      host ? [] : call<Shell[]>("shells"),
      call<Environment>("environment"),
    ])
    if (generation !== current || !active()) return
    const pick = el("select")
    pick.setAttribute("aria-label", tr("切换终端"))
    if (host) {
      folder.textContent = tr("新终端将在 {0} 启动。关闭面板会保留进程。", maskSecrets(host.cwd || env.cwd))
      pick.add(new Option(tr("选择已有终端"), ""))
    }
    for (const tty of entries) pick.add(new Option(tty.title || tty.id, tty.id))
    if (selected) pick.value = selected
    const shell = el("select")
    shell.setAttribute("aria-label", tr("新终端使用的 Shell"))
    for (const item of shells) shell.add(new Option(item.name || item.path, item.path))
    if (shells.length) controls.append(shell)
    const create = action(
      tr("新建终端"),
      async () => {
        if (!active() || !create.isConnected) return
        const id = requestID()
        const request: Record<string, unknown> = {
          id,
          cols: Math.min(80, env.maxCols),
          rows: Math.min(24, env.maxRows),
        }
        if (host?.cwd) request.cwd = host.cwd
        if (!host && shell.value) request.shellPath = shell.value
        try {
          const result = await call<Info>("create", { request })
          if (host && result?.id !== id) throw new Error(tr("主机未确认新建终端，请重新检查。"))
          if (create.isConnected) await refresh(id)
        } catch (error) {
          if (!host) throw error
          if (active()) status.textContent = errorText(error)
        }
      },
      "primary",
    )
    controls.append(create)
    if (!entries.length) {
      status.textContent = host ? tr("当前主机还没有终端") : tr("该会话还没有终端")
      return
    }
    controls.prepend(pick)
    const live = (id: string) => active() && pick.isConnected && id === pick.value
    const actions = [
      action(tr("重连"), () => open(pick.value, env)),
      action(tr("改名"), () => {
        const id = pick.value
        rename(tr("终端名称"), pick.selectedOptions[0].text, async title => {
          if (!live(id)) return
          await call("rename", { id, title })
          if (live(id)) await refresh(id)
        })
      }),
      action(
        tr("结束进程"),
        () => {
          const id = pick.value
          confirmAction(tr("结束终端？"), tr("终端及其子进程将被关闭。"), async () => {
            if (!live(id)) return
            await call("close", { id })
            if (live(id)) await refresh()
          })
        },
        "danger",
      ),
    ]
    controls.append(...actions)
    function selectTerminal() {
      for (const button of actions) button.disabled = !pick.value
      if (!pick.value) status.textContent = tr("选择已有终端")
      void open(pick.value, env).catch(e => report(errorText(e)))
    }
    pick.onchange = selectTerminal
    selectTerminal()
  }

  function select(id: string) {
    sessionId = id
    void refresh().catch(e => {
      if (active() && sessionId === id) status.textContent = errorText(e)
    })
  }
  let dismiss: (() => void) | undefined
  if (host) {
    select("")
  } else {
    const heading = row(el("h2", "", tr("终端")))
    root.prepend(heading)
    async function setup() {
      if (import.meta.env.MODE === "ohos") {
        const connection = await api.promptConnection()
        if (!active()) return
        const result = await rpc<{ ptyUnsupported: boolean }>("terminal/capabilities", { connection })
        if (!active()) return
        if (result.ptyUnsupported) {
          status.textContent = tr("这个引擎没有交互终端，可连 SSH 主机")
          return
        }
      }
      status.textContent = tr("终端运行在所选会话的主机上。离开页面将保留进程。")
      dismiss = hostTerminalButton(heading)
      const pick = await sessionSelect(select, sessionID)
      if (active()) heading.append(pick)
    }
    void setup().catch(e => {
      if (active()) status.textContent = errorText(e)
    })
  }
  return () => {
    closed = true
    dismiss?.()
    clear()
  }
}
