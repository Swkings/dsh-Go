import { Companion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { requestID } from "../requestID"
import { el, errorText, modal } from "../ui"
import { action, card, field, row } from "./common"
import { failure, formatTime } from "./companionMemory"
import { taskForm } from "./companionTaskForm"
import {
  canRun,
  reviewNotes,
  runNotes,
  type Notes,
  type ForegroundFolders,
  type TaskForeground,
} from "./companionTaskForeground"
import { taskResults, type Task } from "./companionTaskResults"

const find = "host.find_draft"
const kinds = translatedLabels({
  [find]: "找草稿",
  "host.notes_to_todo": "整理待办",
  "host.compare_drafts": "对比草稿",
  "host.receipts_to_sheet": "整理票据",
})
const states = translatedLabels({
  queued: "排队中",
  running: "进行中",
  waiting: "等待中",
  unknown: "结果未知",
  done: "已完成",
  partial: "部分完成",
  failed: "失败",
  cancelled: "已取消",
})

interface Capabilities {
  hostStoreId: string
  durableAcceptance: boolean
  kinds: string[]
  notesForeground?: boolean
  sourceRead: boolean
  artifactRead: boolean
  receiptInputs?: { formats: string[] }
}

interface Summary {
  taskId: string
  hostExecutionId: string
  taskRev: number
  state: string
  kind: string
  updatedAtMs: number
}

interface Match {
  sourceRef: string
  relativePath: string
  version: string
  modifiedAtMs: number
  openable: boolean
}

interface Report {
  scope: { displayPath: string; localDate: string; timeZone: string }
  matches: Match[]
  coverage: {
    entriesChecked: number
    matchingCandidates: number
    enumerationComplete: boolean
    entryLimitReached: boolean
    candidateLimitReached: boolean
    gaps: { relativePath: string | null; reason: string }[]
  }
}

function label(task: Summary) {
  return (kinds[task.kind] || tr("任务")) + " · " + (states[task.state] || tr("结果未知"))
}

function taskError(code: string, error: unknown) {
  if (code.includes("dsh/request-not-pending")) return tr("请求已失效，请查看当前主机上的待处理请求。")
  if (code.includes("companion/task-outcome-unknown")) return tr("主机未确认结果，请刷新核对，勿重复提交。")
  if (code.includes("companion/task-storage")) return tr("系统安全存储不可用，请检查是否已解锁。")
  if (code.includes("companion/task-unavailable")) return tr("请直连已启用伙伴任务的主机。")
  if (code.includes("companion/task-store-mismatch") || code.includes("companion/task-execution-mismatch"))
    return tr("任务库或执行记录已更换。请重新打开伙伴任务。")
  if (code.includes("companion/task-not-found")) return tr("主机未找到这项任务。")
  if (code.includes("companion/task-conflict")) return tr("操作未完成，请刷新后重试。")
  if (code.includes("companion/task-forbidden")) return tr("主机拒绝访问伙伴数据。")
  if (code.includes("companion/task-")) return tr("主机无法完成操作，请核对目录和任务要求。")
  return failure(error)
}

export function companionTasks(connection: string) {
  const dialog = modal(tr("伙伴任务"))
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const view = el("div", "tool-list")
  dialog.append(status, view)
  dialog.showModal()
  let capabilities: Capabilities
  let pending: ReturnType<typeof Companion> | undefined
  let foreground: TaskForeground | undefined
  let onIdle: (() => void) | undefined
  function leaveDetail() {
    foreground?.leave()
    foreground = undefined
    onIdle = undefined
  }
  dialog.addEventListener(
    "close",
    () => {
      leaveDetail()
      void pending?.cancel()
    },
    { once: true },
  )

  function request(op: string, args: object = {}) {
    return (pending = Companion(op, { connection, hostStoreId: capabilities.hostStoreId, ...args }))
  }

  async function run(work: () => Promise<void>) {
    if (!dialog.open || view.inert) return
    view.inert = true
    status.textContent = tr("正在加载…")
    try {
      await work()
      status.textContent = ""
    } catch (error) {
      const code = errorText(error)
      status.textContent = taskError(code, error)
    } finally {
      pending = undefined
      view.inert = false
      const next = onIdle
      onIdle = undefined
      next?.()
    }
  }

  const back = () =>
    action(tr("任务列表"), () =>
      run(async () => {
        leaveDetail()
        await list()
      }),
    )

  async function start() {
    capabilities = await (pending = Companion("taskCapabilities", { connection }))
    if (!dialog.open) return
    if (!capabilities.durableAcceptance || !capabilities.hostStoreId) throw new Error("companion/task-unavailable")
    await list()
  }

  async function list(cursor?: string) {
    const { tasks, nextCursor }: { tasks: Summary[]; nextCursor?: string } = await request(
      "tasks",
      cursor ? { cursor } : {},
    )
    if (!dialog.open) return
    if (!cursor) {
      const tools = row()
      if (capabilities.kinds.includes(find) && capabilities.sourceRead)
        tools.append(action(tr("找草稿"), chooseFolder, "primary"))
      for (const kind of ["host.notes_to_todo", "host.compare_drafts", "host.receipts_to_sheet"]) {
        if (!capabilities.kinds.includes(kind)) continue
        if (kind === "host.receipts_to_sheet" && (!capabilities.artifactRead || !capabilities.receiptInputs))
          continue
        tools.append(
          action(kinds[kind], () =>
            taskForm(
              kind,
              view,
              back,
              run,
              request,
              create,
              capabilities.receiptInputs?.formats,
              capabilities.notesForeground === true,
            ),
          ),
        )
      }
      tools.append(action(tr("刷新"), () => run(start)))
      view.replaceChildren(tools)
      if (!tasks.length) view.append(el("p", "muted", tr("暂无任务。")))
    } else {
      view.lastElementChild!.remove()
    }
    for (const task of tasks) {
      view.append(
        row(
          action(label(task), () => run(() => read(task))),
          el("small", "muted", formatTime(task.updatedAtMs)),
        ),
      )
    }
    if (nextCursor) view.append(action(tr("加载更多"), () => run(() => list(nextCursor))))
  }

  function chooseFolder() {
    const path = field(tr("主机目录"))
    path.placeholder = tr("主机上的绝对路径")
    const now = new Date()
    const date = field(
      tr("修改日期"),
      "date",
      new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 10),
    )
    const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
    const next = action(tr("确认目录"), () =>
      run(async () => {
        const localDate = date.value
        const { folderRef, displayPath } = await request("taskFolder", { path: path.value.trim() })
        if (!dialog.open) return
        const args = {
          folderRef,
          scope: "currentLevel",
          localDate,
          timeZone,
          dateBy: "modified",
          extensions: ["md", "txt"],
        }
        view.replaceChildren(
          card(tr("找草稿"), maskSecrets(displayPath)),
          el("p", "", localDate + " · " + timeZone),
          el(
            "p",
            "",
            tr("仅检查这一层的 Markdown 和文本文件。主机会读取匹配的文件，不调用模型。离开后继续执行。"),
          ),
          row(
            back(),
            action(tr("开始查找"), () => run(() => create(find, args)), "primary"),
          ),
        )
      }),
    )
    const validate = () => {
      next.disabled = !date.value || !path.value.trim()
    }
    path.oninput = date.oninput = validate
    validate()
    view.replaceChildren(
      el("h3", "", tr("找草稿")),
      path,
      row(date, el("small", "muted", timeZone)),
      row(back(), next),
    )
    path.focus()
  }

  async function create(kind: string, args: object, foregroundFolders?: ForegroundFolders) {
    const taskId = requestID()
    await submit("createTask", {
      taskId,
      kind,
      args,
      origin: { sourceSessionId: "companion", messageId: requestID(), itemNo: 0 },
      hostSessionId: null,
      deadlineAtMs: null,
      allowQueue: false,
      afterExit: foregroundFolders ? "pause" : "continue",
      ...(foregroundFolders && { foregroundFolders }),
    })
  }

  async function submit(op: string, data: { taskId: string; hostExecutionId?: string; [key: string]: unknown }) {
    try {
      const task = await request(op, data)
      if (dialog.open) detail(task)
    } catch (error) {
      if (!errorText(error).includes("companion/task-outcome-unknown")) throw error
      const { kind, origin, hostSessionId } = data
      const creation =
        op === "createTask"
          ? { kind, origin, hostSessionId, ...(data.afterExit === "pause" && { afterExit: "pause" }) }
          : undefined
      view.replaceChildren(
        card(tr("主机未确认操作结果。请刷新核对，不要重复提交。"), data.taskId),
        row(
          back(),
          action(tr("刷新"), () => run(() => read(data, creation))),
        ),
      )
    }
  }

  async function read(
    { taskId, hostExecutionId }: { taskId: string; hostExecutionId?: string },
    creation?: object,
  ) {
    const task = await request("task", { taskId, hostExecutionId, ...creation })
    if (dialog.open) detail(task)
  }

  function begin(task: Notes) {
    if (!dialog.open || dialog.hidden || foreground) return
    const owner = runNotes(task, connection, capabilities.hostStoreId, dialog, (refresh, error) => {
      if (foreground !== owner) return
      const revisit = () => {
        foreground = undefined
        if (!dialog.open || !dialog.isConnected) return
        if (!refresh || document.hidden) {
          status.textContent = tr("前台授权已撤回。请刷新查看任务进度。")
          return
        }
        void run(async () => {
          await read(task)
          if (error) throw error
        })
      }
      // A stream can finish while a read or approval is pending. Let that
      // operation return first, then reconcile if this detail is still open.
      if (view.inert) onIdle = revisit
      else revisit()
    })
    foreground = owner
    detail(task, false)
  }

  function detail(task: Task, fresh = true) {
    if (foreground && !foreground.matches(task)) leaveDetail()
    const { taskId, hostExecutionId, kind, taskRev, state } = task
    const toolbar = row(
      back(),
      action(tr("刷新"), () => run(() => read(task))),
    )
    const info = card(label(task), formatTime(task.updatedAtMs))
    info.append(el("small", "muted", taskId))
    view.replaceChildren(toolbar, info)
    if (task.foregroundStorageError) info.append(el("p", "problem", tr("系统安全存储不可用，请检查是否已解锁。")))
    if (capabilities.notesForeground === true && canRun(task) && !foreground) {
      const review = action(
        tr("前台运行"),
        () => {
          if (review.isConnected && dialog.open)
            reviewNotes(
              task,
              view,
              () => detail(task),
              () => begin(task),
            )
        },
        "primary",
      )
      toolbar.append(review)
    }
    if (task.cancelRequested && state !== "cancelled") info.append(el("p", "", tr("已请求取消")))
    // Capabilities describe new jobs. Existing executions can outlive a runner's file support.
    else if (["queued", "waiting", "running", "unknown"].includes(state) && Object.hasOwn(kinds, kind)) {
      toolbar.append(
        action(tr("取消任务"), () => {
          leaveDetail()
          view.replaceChildren(
            card(tr("取消这项任务？"), label(task) + " · " + taskId),
            row(
              action(tr("返回"), () => detail(task)),
              action(
                tr("确认取消"),
                () =>
                  run(() =>
                    submit("cancelTask", {
                      taskId,
                      hostExecutionId,
                      kind,
                      expectedTaskRev: taskRev,
                      operationId: requestID(),
                    }),
                  ),
                "danger",
              ),
            ),
          )
        }),
      )
    }
    if (kind === find) {
      for (const step of task.steps) {
        if (step.stepKey === "readInputs" && step.result?.completion)
          matches(task, step.taskRev, step.result.completion)
      }
    } else {
      taskResults(task, view, run, request, capabilities.artifactRead, fresh ? foreground : undefined)
    }
    if (capabilities.artifactRead) {
      for (const file of task.artifacts) {
        if (!["text/plain", "text/markdown"].includes(file.mediaType)) continue
        view.append(action(maskSecrets(file.relativePath), () => run(() => openFile(task, file))))
      }
    }
  }

  function matches(task: Task, taskRev: number, result: Report) {
    const { scope, coverage } = result
    view.append(
      el("h3", "", taskRev === task.taskRev ? tr("任务版本 {0}", taskRev) : tr("历史版本 {0}", taskRev)),
      card(maskSecrets(scope.displayPath), scope.localDate + " · " + scope.timeZone),
      el("p", "", tr("检查了 {0} 项，匹配 {1} 项。", coverage.entriesChecked, coverage.matchingCandidates)),
    )
    if (
      !coverage.enumerationComplete ||
      coverage.gaps.length ||
      coverage.entryLimitReached ||
      coverage.candidateLimitReached
    )
      view.append(el("p", "muted", tr("部分文件未能检查，结果可能不完整。")))
    for (const match of result.matches) {
      const item = card(maskSecrets(match.relativePath), formatTime(match.modifiedAtMs))
      if (capabilities.sourceRead && match.openable)
        item.append(action(tr("查看原文"), () => run(() => openFile(task, { ...match, taskRev }))))
      else item.append(el("small", "muted", tr("无法查看原文。")))
      view.append(item)
    }
  }

  async function openFile(task: Task, file: (Match & { taskRev: number }) | Task["artifacts"][number]) {
    const { taskId, hostExecutionId } = task
    leaveDetail()
    const doc =
      "sourceRef" in file
        ? await request("taskSource", { taskId, hostExecutionId, sourceRef: file.sourceRef })
        : await request("taskArtifact", { taskId, hostExecutionId, artifactId: file.artifactId })
    if (!dialog.open) return
    const available =
      doc.status === "available" &&
      (!("sourceRef" in file) ||
        (doc.taskRev === file.taskRev && doc.relativePath === file.relativePath && doc.version === file.version))
    view.replaceChildren(
      action(tr("返回"), () => detail(task)),
      el("h3", "", maskSecrets(file.relativePath)),
      available
        ? el("pre", "companion-source", maskSecrets(doc.content))
        : el("p", "muted", tr("文件已更改或不可读。请重新核对。")),
    )
  }

  void run(start)
  return dialog
}
