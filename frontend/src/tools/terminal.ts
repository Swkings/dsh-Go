import { tr } from "../i18n"
import { SquareTerminal } from "lucide"
import type { Terminal } from "@xterm/xterm"
import type { FitAddon } from "@xterm/addon-fit"
import { api, rpc, subscribe } from "../api"
import { requestID } from "../requestID"
import type { Tool } from "../shell"
import { el, errorText } from "../ui"
import { action, confirmAction, rename, row, sessionSelect } from "./common"
import "@xterm/xterm/css/xterm.css"

interface Info {
  id: string
  title: string
  state: string
  exitCode?: number
  error?: string
}
interface Size {
  cols: number
  rows: number
}
interface Environment {
  cwd: string
  maxCols: number
  maxRows: number
  maxInputBytes: number
  maxBufferedBytes: number
  scrollback: number
}
interface Shell {
  path: string
  name: string
}
type Input = { type: "write"; data: string } | ({ type: "resize" } & Size)
type Frame =
  | { type: "snapshot"; sequence: number; screen: string; info: Info; writable: boolean }
  | { type: "output"; sequence: number; data: string }
  | { type: "state"; info: Info; writable: boolean }
  | { type: "ack"; sequence: number; refusal?: string }

export function splitInput(text: string, limit: number) {
  const result: string[] = []
  let chunk = ""
  let size = 0
  for (const point of text) {
    const code = point.codePointAt(0)!
    const bytes = code < 128 ? 1 : code < 2048 ? 2 : code < 65536 ? 3 : 4
    if (size + bytes > limit && chunk) {
      result.push(chunk)
      chunk = ""
      size = 0
    }
    size += bytes
    chunk += point
  }
  if (chunk) result.push(chunk)
  return result
}

function attach(
  agentId: string,
  id: string,
  term: Terminal,
  fit: FitAddon,
  status: HTMLElement,
  env: Environment,
) {
  const streamID = requestID()
  const queue: Input[] = []
  let sending = false
  let writable = false
  let lastOutput = -1
  let sequence = 0
  let disposed = false
  let buffered = 0
  const encoder = new TextEncoder()
  function stop(message: string) {
    if (disposed) return
    status.textContent = message
    dispose()
  }
  // One outstanding command preserves ordering across asynchronous Wails calls.
  function flush() {
    if (!writable || sending || !queue.length || disposed) return
    sending = true
    const command = queue.shift()!
    if (command.type === "write") buffered -= encoder.encode(command.data).length
    void api.terminalInput(streamID, { ...command, sequence: ++sequence }).catch(e => stop(errorText(e)))
  }
  function resize() {
    if (!term.element?.clientWidth) return
    const proposed = fit.proposeDimensions()
    if (!proposed) return
    term.resize(Math.min(env.maxCols, proposed.cols), Math.min(env.maxRows, proposed.rows))
    if (!writable) return
    const size: Input = { type: "resize", cols: term.cols, rows: term.rows }
    if (queue.at(-1)?.type === "resize") queue.pop()
    queue.push(size)
    flush()
  }
  function update(info: Info, control: boolean) {
    writable = control && info.state === "running"
    term.options.disableStdin = !writable
    status.textContent =
      info.error ||
      (info.state === "running"
        ? writable
          ? tr("可输入")
          : tr("只读")
        : tr("已退出 · {0}", info.exitCode ?? info.state))
    if (!writable) {
      queue.length = 0
      buffered = 0
    }
  }
  const input = term.onData(data => {
    if (!writable) return
    const bytes = encoder.encode(data).length
    if (buffered + bytes > env.maxBufferedBytes) {
      status.textContent = tr("输入超过主机缓冲上限，本次未发送。请分段粘贴。")
      return
    }
    buffered += bytes
    for (const chunk of splitInput(data, env.maxInputBytes)) queue.push({ type: "write", data: chunk })
    flush()
  })
  const observer = new ResizeObserver(resize)
  observer.observe(term.element!.parentElement!)
  const retain = subscribe("terminal/retain", { sessionId: agentId, id }, () => {}, stop)
  const detach = subscribe<Frame>(
    "terminal/attach",
    { agentId, id },
    frame => {
      switch (frame.type) {
        case "snapshot":
          lastOutput = frame.sequence
          term.write(frame.screen)
          update(frame.info, frame.writable)
          resize()
          term.focus()
          break
        case "output":
          if (++lastOutput !== frame.sequence) return stop(tr("输出中断，请重新连接终端"))
          term.write(frame.data)
          break
        case "state":
          update(frame.info, frame.writable)
          break
        case "ack":
          if (frame.sequence !== sequence || !sending) return stop(tr("输入确认顺序异常"))
          if (frame.refusal) return stop(frame.refusal)
          sending = false
          flush()
          break
      }
    },
    stop,
    streamID,
  )
  function dispose() {
    disposed = true
    observer.disconnect()
    input.dispose()
    term.options.disableStdin = true
    retain()
    detach()
  }
  return dispose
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
  mount(root, ctx) {
    let sessionId = ""
    let detach: (() => void) | undefined
    let generation = 0
    const heading = row(el("h2", "", tr("终端")))
    const controls = el("div", "tool-row")
    const screen = el("div")
    const status = el("p", "muted", tr("终端运行在所选会话的主机上。离开页面将保留进程。"))
    root.append(heading, controls, status, screen)
    function clear() {
      generation++
      detach?.()
      detach = undefined
      screen.replaceChildren()
    }
    async function open(id: string, env: Environment) {
      clear()
      if (!id) return
      const current = generation
      const [{ Terminal }, { FitAddon }] = await Promise.all([import("@xterm/xterm"), import("@xterm/addon-fit")])
      if (current !== generation) return
      const term = new Terminal({
        fontSize: 14,
        fontFamily: "ui-monospace, monospace",
        scrollback: env.scrollback,
        theme: { background: "#15181e" },
        disableStdin: true,
      })
      const fit = new FitAddon()
      term.loadAddon(fit)
      const panel = el("div", "pty-panel")
      screen.append(panel)
      term.open(panel)
      status.textContent = tr("正在连接…")
      const dispose = attach(sessionId, id, term, fit, status, env)
      detach = () => {
        dispose()
        term.dispose()
      }
    }
    async function refresh(selected = "") {
      if (!heading.isConnected) return
      clear()
      controls.replaceChildren()
      if (!sessionId) return
      const current = generation
      const agentId = sessionId
      const [entries, shells, env] = await Promise.all([
        rpc<Info[]>("terminal/list", { sessionId }),
        rpc<Shell[]>("terminal/shells", { agentId }),
        rpc<Environment>("terminal/environment", { agentId }),
      ])
      if (generation !== current) return
      const pick = el("select")
      pick.setAttribute("aria-label", tr("切换终端"))
      for (const tty of entries) pick.add(new Option(tty.title || tty.id, tty.id))
      if (selected) pick.value = selected
      pick.onchange = () => {
        void open(pick.value, env).catch(e => ctx.notify(errorText(e)))
      }
      const shell = el("select")
      shell.setAttribute("aria-label", tr("新终端使用的 Shell"))
      for (const item of shells) shell.add(new Option(item.name || item.path, item.path))
      if (shells.length) controls.append(shell)
      controls.append(
        action(
          tr("新建终端"),
          async () => {
            const id = requestID()
            await rpc("terminal/create", {
              agentId,
              request: { id, cols: 80, rows: 24, shellPath: shell.value || undefined },
            })
            if (sessionId === agentId) await refresh(id)
          },
          "primary",
        ),
      )
      if (!entries.length) {
        status.textContent = tr("该会话还没有终端")
        return
      }
      controls.prepend(pick)
      controls.append(
        action(tr("重连"), () => open(pick.value, env)),
        action(tr("改名"), () => {
          const id = pick.value
          rename(tr("终端名称"), pick.selectedOptions[0].text, async title => {
            await rpc("terminal/rename", { agentId, id, title })
            await refresh(id)
          })
        }),
        action(
          tr("结束进程"),
          () => {
            const id = pick.value
            confirmAction(tr("结束终端？"), tr("终端及其子进程将被关闭。"), async () => {
              await rpc("terminal/close", { agentId, id })
              await refresh()
            })
          },
          "danger",
        ),
      )
      await open(pick.value, env)
    }
    void sessionSelect(id => {
      sessionId = id
      void refresh().catch(e => {
        status.textContent = errorText(e)
      })
    }, ctx.sessionID)
      .then(select => heading.append(select))
      .catch(e => ctx.notify(errorText(e)))
    return clear
  },
}
