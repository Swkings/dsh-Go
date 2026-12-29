import { tr } from "../i18n"
import type { Terminal } from "@xterm/xterm"
import type { FitAddon } from "@xterm/addon-fit"
import { api, subscribe } from "../api"
import { requestID } from "../requestID"
import { el, errorText } from "../ui"
import "@xterm/xterm/css/xterm.css"

export interface Info {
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
export interface Environment {
  cwd: string
  maxCols: number
  maxRows: number
  maxInputBytes: number
  maxBufferedBytes: number
  scrollback: number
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

type Owner = { agentId: string } | { connection: string }

function attach(
  owner: Owner,
  id: string,
  term: Terminal,
  fit: FitAddon,
  status: HTMLElement,
  env: Environment,
) {
  const host = "connection" in owner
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
      (!host && info.error) ||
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
  const disconnected = (reason: string) => stop(host ? tr("终端连接已结束") : reason)
  const retain = subscribe(
    host ? "hostTerminal/retain" : "terminal/retain",
    host ? { connection: owner.connection, id } : { sessionId: owner.agentId, id },
    () => {},
    disconnected,
  )
  const detach = subscribe<Frame>(
    host ? "hostTerminal/follow" : "terminal/attach",
    { ...owner, id },
    frame => {
      if (disposed) return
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
    disconnected,
    streamID,
    host ? () => stop(tr("终端连接已结束")) : undefined,
  )
  function dispose() {
    if (disposed) return
    disposed = true
    observer.disconnect()
    input.dispose()
    term.options.disableStdin = true
    retain()
    detach()
  }
  return dispose
}

export async function openTerminal(
  screen: HTMLElement,
  status: HTMLElement,
  owner: Owner,
  id: string,
  env: Environment,
  active: () => boolean,
) {
  const [{ Terminal }, { FitAddon }] = await Promise.all([import("@xterm/xterm"), import("@xterm/addon-fit")])
  if (!active()) return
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
  const dispose = attach(owner, id, term, fit, status, env)
  return () => {
    dispose()
    term.dispose()
  }
}
