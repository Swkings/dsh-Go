import { Companion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { requestID } from "../requestID"
import { el } from "../ui"
import { action, card, row } from "./common"
import type { Task } from "./companionTaskResults"

export type ForegroundFolders = { input: string; output: string }
export type Notes = Task & {
  origin: NonNullable<Task["origin"]>
  agreement: { args: { localDate: string; timeZone: string; outputName: string } }
  foregroundFolders: ForegroundFolders
}

export function canRun(task: Task): task is Notes {
  return (
    task.kind === "host.notes_to_todo" &&
    task.agreement?.afterExit === "pause" &&
    task.canRunForeground === true &&
    !task.foregroundStorageError &&
    !!task.origin &&
    !!task.foregroundFolders &&
    !task.cancelRequested &&
    ["queued", "waiting", "running", "unknown"].includes(task.state)
  )
}

export function reviewNotes(task: Notes, view: HTMLElement, back: () => void, start: () => void) {
  const folders = task.foregroundFolders
  const { localDate, timeZone, outputName } = task.agreement.args
  const accept = action(
    tr("确认前台运行"),
    () => {
      if (accept.isConnected && !document.hidden) start()
    },
    "primary",
  )
  view.replaceChildren(
    card(tr("笔记目录"), maskSecrets(folders.input)),
    el("p", "", tr("修改日期") + " · " + localDate + " · " + timeZone),
    el(
      "p",
      "",
      tr("只读取该目录下符合修改日期的 .md 和 .txt 文件，不含子目录。最多 20 份，每份 64 KiB，合计 256 KiB。"),
    ),
    el("p", "", tr("主机会把文件名和完整正文交给模型整理待办，可能产生费用。")),
    card(tr("输出目录"), maskSecrets(folders.output)),
    el("p", "memory-text", tr("新建文件") + " · " + maskSecrets(outputName)),
    el("small", "muted", tr("只在上述目录新建文件，不覆盖已有文件，不修改原件。")),
    el("p", "", tr("离开详情或切到后台会撤回前台授权。已提交的模型请求仍可能计费。")),
    row(action(tr("返回"), back), accept),
  )
  const dialog = view.closest("dialog")
  if (dialog) dialog.scrollTop = 0
}

export type TaskForeground = ReturnType<typeof runNotes>

// The foreground request owns the Host response stream. Short task reads and
// approval cards must remain available for the lifetime of that request.
export function runNotes(
  task: Notes,
  connection: string,
  hostStoreId: string,
  dialog: HTMLDialogElement,
  finished: (refresh: boolean, error?: unknown) => void,
) {
  const { taskId, hostExecutionId, kind, taskRev: expectedTaskRev, origin } = task
  const foregroundId = requestID()
  const command = { connection, hostStoreId, taskId, hostExecutionId, kind, expectedTaskRev, origin, foregroundId }
  const lifetime = new AbortController()
  const { signal } = lifetime
  const banner = row(
    el("span", "", tr("前台运行中。请刷新查看进度和审批。")),
    action(tr("停止前台运行"), () => stop(true)),
  )
  const running = Companion("runTaskForeground", command)
  dialog.querySelector("header")!.after(banner)
  const removed = new MutationObserver(() => {
    if (!dialog.isConnected || !dialog.open || dialog.hidden) leave()
  })
  removed.observe(document.body, { childList: true })
  removed.observe(dialog, { attributes: true, attributeFilter: ["open", "hidden"] })
  function retire() {
    lifetime.abort()
    removed.disconnect()
    banner.remove()
  }
  function complete(error?: unknown) {
    if (signal.aborted) return
    retire()
    finished(true, error)
  }
  function stop(refresh: boolean) {
    if (signal.aborted) return
    retire()
    const stopped = Companion("stopTaskForeground", command)
    void running.cancel()
    void stopped.then(
      () => finished(refresh),
      error => finished(refresh, error),
    )
  }
  function leave() {
    stop(false)
  }
  function matches(next: Task) {
    return (
      canRun(next) &&
      next.taskId === taskId &&
      next.hostExecutionId === hostExecutionId &&
      next.taskRev === expectedTaskRev &&
      next.origin.sourceSessionId === origin.sourceSessionId &&
      next.origin.messageId === origin.messageId &&
      next.origin.itemNo === origin.itemNo
    )
  }
  dialog.addEventListener("close", leave, { signal })
  // A split-screen window may lose focus while it is still visible.
  window.addEventListener("blur", leave, { signal })
  window.addEventListener("pagehide", leave, { signal })
  window.addEventListener("dsh:ohos-unavailable", leave, { signal })
  document.addEventListener("freeze", leave, { signal })
  document.addEventListener(
    "visibilitychange",
    () => {
      if (document.hidden) leave()
    },
    { signal },
  )
  void running.then(() => complete(), complete)
  return { foregroundId, signal, matches, leave }
}
