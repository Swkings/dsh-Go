import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"
import { action, card, field, row } from "./common"
import type { ForegroundFolders } from "./companionTaskForeground"

type Folder = { folderRef: string; displayPath: string }
type Source = { sourceRef: string; version: string }

function leaf(name: string, formats: string[]) {
  const extension = /\.([a-z]+)$/i.exec(name)
  return (
    name.length <= 255 &&
    !/[\\/\x00-\x1f\x7f]/.test(name) &&
    !!extension &&
    formats.includes(extension[1].toLowerCase())
  )
}

function selectedFile(label: string, directory: string, name: string) {
  const file = card(label)
  file.append(el("p", "companion-source", maskSecrets(directory) + "\n" + maskSecrets(name)))
  return file
}

export function taskForm(
  kind: string,
  view: HTMLElement,
  back: () => HTMLButtonElement,
  run: (work: () => Promise<void>) => Promise<void>,
  request: (op: string, args: object) => Promise<any>,
  create: (kind: string, args: object, folders?: ForegroundFolders) => Promise<void>,
  receiptFormats?: string[],
  notesForeground = false,
) {
  const notes = kind === "host.notes_to_todo"
  const receipts = kind === "host.receipts_to_sheet"
  const title = notes ? tr("整理待办") : receipts ? tr("整理票据") : tr("对比草稿")
  const formats = receipts ? (receiptFormats ?? []) : ["md", "txt"]
  const form = el("div", "tool-list")
  form.append(
    el("h3", "", title),
    el("small", "muted", tr("请填写主机上的绝对路径。先核对目录和文件信息，确认创建后才读取正文。")),
  )
  const now = new Date()
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const today = new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
  const date = field(tr("修改日期"), "date", today)
  const folder = field(tr("笔记目录"))
  if (notes) {
    form.append(folder, row(el("span", "", tr("修改日期")), date, el("small", "muted", timeZone)))
  } else {
    const limits = receipts ? tr("请选择四份不同的票据，每份不超过 4 MiB。") : tr("每份草稿不超过 64 KiB。")
    form.append(el("small", "muted", formats.join(" / ") + " · " + limits))
    if (formats.includes("pdf")) form.append(el("small", "muted", tr("PDF 最多 5 页，仅提取文字。")))
  }

  const labels = notes
    ? []
    : receipts
      ? [1, 2, 3, 4].map(n => tr("票据 {0}", n))
      : [tr("草稿 {0}", "A"), tr("草稿 {0}", "B")]
  const files = labels.map(label => {
    const path = field(label + " · " + tr("主机目录"))
    const name = field(label + " · " + tr("文件名"))
    form.append(el("strong", "", label), path, name)
    return { label, path, name }
  })
  const output = field(tr("输出目录"))
  const filename = field(tr("新文件名") + (receipts ? " (.xlsx)" : " (.md / .txt)"))
  const writes = notes || receipts
  if (writes) form.append(el("strong", "", tr("新建文件")), output, filename)
  const pause = el("input")
  pause.type = "checkbox"
  if (notes && notesForeground) {
    const label = el("label")
    label.append(pause, tr("仅在任务详情页前台运行，离开后暂停"))
    form.append(label)
  }
  const review = action(tr("核对目录和文件"), () => run(prepare), "primary")
  function validate() {
    const unique = new Set(files.map(f => JSON.stringify([f.path.value.trim(), f.name.value.trim()])))
    review.disabled =
      (notes && (!date.value || !folder.value.trim())) ||
      (receipts && unique.size !== 4) ||
      files.some(f => !f.path.value.trim() || !leaf(f.name.value.trim(), formats)) ||
      (writes && (!output.value.trim() || !leaf(filename.value.trim(), receipts ? ["xlsx"] : formats)))
  }
  for (const input of form.querySelectorAll("input")) input.oninput = validate
  form.append(row(back(), review))
  validate()
  view.replaceChildren(form)
  form.querySelector("input")!.focus()

  async function prepare() {
    const dialog = view.closest("dialog")
    const current = () => form.isConnected && (!dialog || dialog.open)
    const folders = new Map<string, Folder>()
    async function bind(path: string) {
      if (!folders.has(path)) folders.set(path, await request("taskFolder", { path }))
      return folders.get(path)!
    }
    const page = el("div", "tool-list")
    page.append(el("h3", "", title))
    const sources: Source[] = []
    // The dialog owns one cancellable request. Never start the next binding after dismissal.
    for (const file of files) {
      const { folderRef, displayPath } = await bind(file.path.value.trim())
      if (!current()) return
      const name = file.name.value.trim()
      const { sourceRef, version, displayName } = await request("taskInput", { folderRef, name, kind })
      if (!current()) return
      sources.push({ sourceRef, version })
      page.append(selectedFile(file.label, displayPath, displayName))
    }

    const args: Record<string, unknown> = {}
    let foreground: ForegroundFolders | undefined
    if (notes) {
      const { folderRef, displayPath } = await bind(folder.value.trim())
      if (!current()) return
      if (pause.checked) foreground = { input: displayPath, output: "" }
      Object.assign(args, { folderRef, localDate: date.value, timeZone, dateBy: "modified" })
      page.append(
        card(tr("笔记目录"), maskSecrets(displayPath)),
        el("p", "", tr("修改日期") + " · " + date.value + " · " + timeZone),
        el(
          "p",
          "",
          tr("只读取该目录下符合修改日期的 .md 和 .txt 文件，不含子目录。最多 20 份，每份 64 KiB，合计 256 KiB。"),
        ),
        el("p", "", tr("主机会把文件名和完整正文交给模型整理待办，可能产生费用。")),
      )
    } else if (receipts) {
      args.inputs = sources
      page.append(el("p", "", tr("主机仅按规则读取这四份票据，提取日期、项目、金额和来源。不调用模型。")))
    } else {
      Object.assign(args, { a: sources[0], b: sources[1], maxHighlights: 3 })
      page.append(
        el(
          "p",
          "",
          tr(
            "主机仅读取这两份草稿，不修改原件。若调用模型筛选最多三处重点改动，将发送文件名和完整正文，可能产生费用。",
          ),
        ),
      )
    }
    if (writes) {
      const { folderRef, displayPath } = await bind(output.value.trim())
      if (!current()) return
      if (foreground) foreground.output = displayPath
      const outputName = filename.value.trim()
      Object.assign(args, { outputDirRef: folderRef, outputName, writeMode: "createNew" })
      page.append(
        selectedFile(tr("新建文件"), displayPath, outputName),
        el("small", "muted", tr("只在上述目录新建文件，不覆盖已有文件，不修改原件。")),
      )
    }
    page.append(
      el(
        "small",
        "muted",
        foreground ? tr("创建后等待。请在详情页核对并启动前台运行。") : tr("离开后任务继续执行。"),
      ),
      row(
        back(),
        action(tr("编辑"), () => view.replaceChildren(form)),
        action(
          tr("确认创建"),
          () => run(() => (foreground ? create(kind, args, foreground) : create(kind, args))),
          "primary",
        ),
      ),
    )
    view.replaceChildren(page)
    if (dialog) dialog.scrollTop = 0
  }
}
