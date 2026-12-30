import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"
import { action, card, row } from "./common"
import { taskApproval } from "./companionTaskApproval"
import type { ForegroundFolders, TaskForeground } from "./companionTaskForeground"

interface Artifact {
  artifactId: string
  taskRev: number
  mediaType: string
  relativePath: string
  size: number
  sha256: string
}

// The completion shape belongs to the task kind and step, not to the task as a whole.
export interface Task {
  taskId: string
  hostExecutionId: string
  taskRev: number
  state: string
  kind: string
  updatedAtMs: number
  cancelRequested: boolean
  canRunForeground?: boolean
  foregroundStorageError?: boolean
  foregroundFolders?: ForegroundFolders
  origin?: { sourceSessionId: string; messageId: string; itemNo: number } | null
  waitReason?: string | null
  approval?: { taskRev: number } | null
  agreement?: { afterExit?: string; args: { outputName?: string; localDate?: string; timeZone?: string } } | null
  steps: { taskRev: number; stepKey: string; state: string; result?: { completion?: any } | null }[]
  artifacts: Artifact[]
}

const reasons = translatedLabels({
  foreground_required: "此任务需要原客户端在前台运行。",
  foreground_control_unavailable: "主机不支持此任务的前台执行方式。",
  host_initial_opportunity_lost: "任务未能及时启动。",
  deadline_expired: "任务已超过截止时间。",
  host_deadline: "任务已超过截止时间。",
  original_create_missing: "主机尚未收到原始任务。",
  no_matching_inputs: "没有符合条件的笔记。",
  output_exists: "输出文件已存在。",
  input_file_count_limit: "输入文件数量或大小超出限制。",
  input_file_size_limit: "输入文件数量或大小超出限制。",
  input_total_size_limit: "输入文件数量或大小超出限制。",
  model_input_limit: "输入内容超出模型限制。",
  publication_unconfirmed: "主机尚未确认文件已写入。",
  model_channel_unavailable: "模型服务不可用。",
  receipt_fields_unavailable: "没有可核实的票据字段。",
})

function heading(task: Task, revision: number) {
  return revision === task.taskRev ? tr("任务版本 {0}", revision) : tr("历史版本 {0}", revision)
}

function note(text: string) {
  return el("p", "muted", text)
}

function notes(task: Task, view: HTMLElement) {
  const steps = task.steps.filter(s => s.taskRev === task.taskRev).reverse()
  const inputs = steps.find(s => s.stepKey === "readInputs")?.result?.completion
  if (inputs?.gapCount > 0) view.append(note(tr("部分文件未能检查，结果可能不完整。")))
  const model = steps.find(s => s.stepKey === "model")
  const result = model?.result?.completion
  if (model?.state === "done" && Number.isInteger(result?.sourceCount) && Number.isInteger(result?.itemCount)) {
    view.append(note(tr("模型从 {0} 份笔记中提取了 {1} 项待办。", result.sourceCount, result.itemCount)))
    if (
      task.waitReason !== "publication_unconfirmed" &&
      !task.artifacts.some(file => file.taskRev === task.taskRev)
    )
      view.append(note(tr("主机尚未确认文件已写入。")))
  } else if (model?.state === "unknown") view.append(note(tr("模型提取结果未知。")))
  else if (model?.state === "failed") view.append(note(tr("模型提取失败。")))
}

interface Source {
  sourceRef: string
  version: string
  displayName: string
  readComplete: boolean
  verifiedAtPublish: boolean
}

interface Side {
  paragraphs: { from: number; to: number } | null
  boundary: { beforeParagraph: number | null; afterParagraph: number | null } | null
  lineStart: number
  lineEnd: number
  excerpts: { text: string }[]
}

interface Comparison {
  published: boolean
  sources: (Source & { side: "a" | "b" })[]
  coverage: { comparisonComplete: boolean; totalChangeGroups: number | null; gaps: unknown[] }
  identical: boolean | null
  selection: string
  differences: { id: string; a: Side; b: Side }[]
  suggestions: { status: string; items: { differenceId: string; practice: string }[] }
}

function range(from: number, to: number) {
  return to > from ? from + "–" + to : String(from)
}

function position(side: Side) {
  if (side.paragraphs) return tr("第 {0} 段", range(side.paragraphs.from, side.paragraphs.to))
  const before = side.boundary?.beforeParagraph
  const after = side.boundary?.afterParagraph
  if (before && before === after) return tr("第 {0} 段", before)
  if (before && after) return tr("第 {0} 段与第 {1} 段之间", before, after)
  if (before) return tr("第 {0} 段之后", before)
  if (after) return tr("第 {0} 段之前", after)
  return tr("第 {0} 行", range(side.lineStart, side.lineEnd - 1))
}

function comparison(panel: HTMLElement, report: Comparison) {
  const { differences, suggestions, coverage } = report
  if (!report.published) panel.append(note(tr("此报告尚未发布。")))
  for (const source of report.sources) {
    panel.append(
      el(
        "strong",
        "",
        (source.side === "a" ? tr("A · 旧稿") : tr("B · 新稿")) + " · " + maskSecrets(source.displayName),
      ),
    )
    if (!source.readComplete) panel.append(note(tr("原件未能完整读取。")))
    else if (!source.verifiedAtPublish) panel.append(note(tr("发布时未能核实原件。")))
  }
  if (!coverage.comparisonComplete || coverage.gaps.length) panel.append(note(tr("对比结果或建议可能不完整。")))
  if (report.identical) panel.append(note(tr("两份草稿内容相同。")))
  if (coverage.totalChangeGroups)
    panel.append(note(tr("共 {0} 处差异，显示 {1} 处。", coverage.totalChangeGroups, differences.length)))
  if (report.selection === "source_order" && differences.length) panel.append(note(tr("按原文顺序显示。")))
  for (const [index, change] of differences.entries()) {
    panel.append(el("h4", "", tr("差异 {0}", index + 1)))
    for (const side of ["a", "b"] as const) {
      const part = change[side]
      panel.append(note(side.toUpperCase() + " · " + position(part)))
      if (!part.excerpts.length) panel.append(note(tr("此处没有摘录。")))
      for (const quote of part.excerpts) panel.append(el("pre", "companion-source", maskSecrets(quote.text)))
    }
  }
  if (suggestions.status === "available") {
    panel.append(el("h4", "", tr("模型建议")))
    for (const item of suggestions.items) {
      const index = differences.findIndex(change => change.id === item.differenceId)
      if (index >= 0) panel.append(el("p", "", tr("差异 {0}", index + 1) + " · " + maskSecrets(item.practice)))
    }
  } else if (suggestions.status === "unknown") panel.append(note(tr("模型建议的结果未知。")))
  else if (suggestions.status === "unavailable") panel.append(note(tr("没有可用的模型建议。")))
}

interface ReceiptField {
  state: string
  value: string | null
  evidence: { quote: string; page: number | null; lineStart: number; lineEnd: number } | null
}

interface Receipts {
  sources: (Source & { parseComplete: boolean; textLayerOnly: boolean; reason: string | null })[]
  rows: ({ sourceRef: string; version: string } & Record<"date" | "item" | "amount", ReceiptField>)[]
  coverage: { inputCount: number; rowsWithVerifiedFields: number; gaps: { field: string; sourceRef: string }[] }
}

function receipts(panel: HTMLElement, report: Receipts) {
  const { sources, coverage } = report
  panel.append(
    note(tr("{0} 份票据中有 {1} 份包含已核实字段。", coverage.inputCount, coverage.rowsWithVerifiedFields)),
  )
  const labels = { date: tr("日期"), item: tr("票据项目"), amount: tr("金额") }
  for (const source of sources) {
    panel.append(el("h4", "", maskSecrets(source.displayName)))
    if (source.textLayerOnly) panel.append(note(tr("只检查了 PDF 文本层。")))
    if (!source.readComplete) panel.append(note(tr("原件未能完整读取。")))
    else if (source.reason === "pdf_empty_text") panel.append(note(tr("PDF 中没有可提取的文本。")))
    else if (!source.parseComplete) panel.append(note(tr("未能解析票据。")))
    const changed = coverage.gaps.some(g => g.sourceRef === source.sourceRef && g.field === "verification")
    if (changed) panel.append(note(tr("发布时未能核实原件。")))
    const entry = report.rows.find(r => r.sourceRef === source.sourceRef && r.version === source.version)
    for (const key of ["date", "item", "amount"] as const) {
      const field = entry?.[key]
      if (changed || field?.state !== "verified" || !field.value || !field.evidence) {
        panel.append(note(labels[key] + " · " + tr("未核实")))
        continue
      }
      const { lineStart, lineEnd, quote, page } = field.evidence
      panel.append(el("p", "", labels[key] + " · " + maskSecrets(field.value)))
      const lines = tr("第 {0} 行", range(lineStart, lineEnd))
      panel.append(note(page == null ? lines : tr("第 {0} 页", page) + " · " + lines))
      panel.append(el("pre", "companion-source", maskSecrets(quote)))
    }
  }
}

type Run = (work: () => Promise<void>) => Promise<void>
type Request = (op: string, args: object) => Promise<any>

function workbook(task: Task, file: Artifact, view: HTMLElement, run: Run, request: Request) {
  const { taskId, hostExecutionId } = task
  const { artifactId, relativePath, mediaType, size, sha256 } = file
  const panel = card(maskSecrets(relativePath), heading(task, file.taskRev))
  const review = el("div", "tool-list")
  const current = () => review.isConnected && review.closest("dialog")?.open !== false
  const status = note("")
  status.setAttribute("role", "status")
  const open = action(tr("导出 XLSX"), () => {
    status.textContent = ""
    review.replaceChildren(
      note(tr("{0} 字节", size) + " · SHA-256 " + sha256),
      note(tr("工作簿可能含有私人信息。保存前将向主机核对原件。")),
      row(
        action(tr("取消"), () => review.replaceChildren()),
        action(
          tr("确认导出"),
          () =>
            run(async () => {
              if (!current() || !review.childElementCount) return
              const result = await request("exportTaskWorkbook", {
                taskId,
                hostExecutionId,
                artifact: { artifactId, relativePath, mediaType, size, sha256 },
              })
              if (!current()) return
              review.replaceChildren()
              if (result.saved === true) status.textContent = tr("工作簿已保存。")
            }),
          "primary",
        ),
      ),
    )
  })
  panel.append(open, review, status)
  view.append(panel)
}

export function taskResults(
  task: Task,
  view: HTMLElement,
  run: Run,
  request: Request,
  artifactRead: boolean,
  foreground?: TaskForeground,
): void {
  const compare = task.kind === "host.compare_drafts"
  if (!compare && task.kind !== "host.receipts_to_sheet" && task.kind !== "host.notes_to_todo") return
  const args = task.agreement?.args
  if (args?.outputName) view.append(el("strong", "", maskSecrets(args.outputName)))
  if (args?.localDate && args.timeZone) view.append(note(args.localDate + " · " + args.timeZone))
  if (task.approval?.taskRev === task.taskRev && !task.cancelRequested && task.state === "waiting")
    view.append(taskApproval(task, run, request, foreground))
  const reason = reasons[task.waitReason ?? ""]
  if (
    reason &&
    !(task.waitReason === "foreground_required" && (task.canRunForeground || task.foregroundStorageError))
  )
    view.append(note(reason))
  if (task.kind === "host.notes_to_todo") return notes(task, view)

  // A retained observation may precede a published report in the same revision.
  // A retry must not replace that report with an unfinished attempt.
  const reports = new Map<number, { published: boolean; value: Comparison | Receipts }>()
  for (const step of task.steps) {
    const result = step.result?.completion
    const value = compare ? step.stepKey === "report" && result : result?.report
    if (!value || reports.get(step.taskRev)?.published) continue
    reports.set(step.taskRev, { published: compare ? result.published === true : !!result.artifactId, value })
  }
  for (const [revision, report] of reports) {
    const panel = card(heading(task, revision))
    if (compare) comparison(panel, report.value as Comparison)
    else receipts(panel, report.value as Receipts)
    view.append(panel)
  }
  if (!compare && artifactRead) {
    for (const file of task.artifacts)
      if (file.mediaType === "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
        workbook(task, file, view, run, request)
  }
}
