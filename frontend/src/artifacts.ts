import { System } from "@wailsio/runtime"
import { ChevronRight, Download, Eye, File, Files, Image as ImageIcon, Share2 } from "lucide"
import type { Artifact, TurnArtifacts } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api } from "./api"
import { tr } from "./i18n"
import { maskSecrets, withoutAppNotes } from "./privacy"
import { button, el, icon, iconButton, modal, setIconTitle } from "./ui"
import "./artifacts.css"

function caption(group: TurnArtifacts) {
  return group.files?.[0]?.origin === "delivered"
    ? tr("第 {0} 轮交付", group.turn)
    : tr("第 {0} 轮生成", group.turn)
}

function description(file: Artifact) {
  if (file.description) return maskSecrets(withoutAppNotes(file.description))
  if (file.origin === "linked") return tr("回复中的本地链接")
  return maskSecrets(file.path)
}

function fileRow(file: Artifact, open: () => void) {
  const image = /\.(png|jpe?g|webp|gif|bmp)$/i.test(file.path)
  const row = button("", image ? ImageIcon : File, "artifact-file")
  const info = el("span")
  const name = maskSecrets(file.path).split(/[\\/]/).at(-1)!
  info.append(el("bdi", "", name), el("small", "", description(file)))
  row.append(info, icon(ChevronRight, 15))
  row.onclick = () => {
    if (row.isConnected) open()
  }
  return row
}

// The current Host file can differ from the file at the original turn.
// Opening a card or switching rows never requests its contents.
function review(
  id: string,
  scope: string,
  groups: TurnArtifacts[],
  partial: boolean,
  selected?: [TurnArtifacts, Artifact],
) {
  const dialog = modal(tr("对话交付物"))
  dialog.className = "artifact-review"
  const body = el("div", "artifact-body")
  dialog.append(body)
  let pending: ReturnType<typeof api.previewArtifact | typeof api.downloadArtifact | typeof api.openArtifact> | undefined
  dialog.addEventListener("close", () => {
    void pending?.cancel?.()
    body.replaceChildren()
  })

  function list() {
    body.replaceChildren()
    if (partial) body.append(el("small", "", tr("还有更早的消息未加载。")))
    for (const group of groups.slice().reverse()) {
      body.append(el("h3", "", caption(group)))
      for (const file of group.files ?? []) body.append(fileRow(file, () => detail(group, file)))
    }
  }

  function detail(group: TurnArtifacts, file: Artifact) {
    const path = file.path
    const heading = el("div", "artifact-heading")
    const back = button(tr("返回列表"))
    back.onclick = list
    heading.append(back, el("strong", "", caption(group)))
    body.replaceChildren(heading, el("bdi", "artifact-path", maskSecrets(path)))
    if (file.description || file.origin === "linked") body.append(el("span", "", description(file)))
    const systemDocument =
      import.meta.env.MODE !== "ohos" && /\.(?:pdf|docx?|xlsx?|pptx?)$/i.test(path) && System.IsIOS()
    body.append(
      el(
        "small",
        "",
        systemDocument
          ? tr("将读取主机上的完整原件，内容可能已变更。系统预览不会遮挡敏感信息。选择其他应用后，原件会交给该应用。")
          : tr("预览和另存读取主机上的当前文件，内容可能已变更。"),
      ),
    )
    const actions = el("div", "actions")
    const preview = button(systemDocument ? tr("系统预览") : tr("预览"), Eye, "artifact-preview")
    const openWith = button(tr("用其他应用打开"), Share2, "artifact-open-with")
    const save = button(tr("另存为"), Download, "artifact-save")
    if (
      systemDocument ||
      /\.(?:png|jpe?g|webp|gif|bmp|txt|md|markdown|csv|tsv|jsonl?|xml|html?|svg|log|ics|vcf|yml|yaml|toml|js|ts|css|py|go|dart)$/i.test(
        path,
      )
    )
      actions.append(preview)
    actions.append(save)
    if (systemDocument) actions.append(openWith)
    const status = el("small")
    status.setAttribute("role", "status")
    const stage = el("div", "artifact-stage")
    body.append(actions, status, stage)
    const live = () => dialog.open && stage.isConnected
    const fail = () => {
      status.className = "problem"
      status.textContent = tr("无法预览此文件，请检查文件类型和访问权限。")
    }
    async function run(action: "save" | "preview" | "open") {
      if (!live() || pending) return
      back.disabled = preview.disabled = openWith.disabled = save.disabled = true
      status.className = ""
      status.textContent = tr("正在读取…")
      stage.replaceChildren()
      try {
        if (action === "save") {
          const saved = await (pending = api.downloadArtifact(id, scope, group.endSeq, path))
          if (live()) status.textContent = saved ? tr("文件已保存") : ""
          return
        }
        if (systemDocument) {
          await (pending = api.openArtifact(id, scope, group.endSeq, path, action === "open"))
          if (live()) status.textContent = ""
          return
        }
        const result = await (pending = api.previewArtifact(id, scope, group.endSeq, path))
        if (!live()) return
        status.textContent = ""
        if (result.image) {
          // Never assign a remote URL or render active content in the WebView.
          if (!/^data:image\/(?:png|jpeg|webp|gif|bmp);base64,/.test(result.image)) return fail()
          const image = el("img")
          image.alt = maskSecrets(path)
          image.onerror = () => {
            if (stage.contains(image)) fail()
          }
          image.src = result.image
          stage.append(image)
        } else {
          if (result.partial) status.textContent = tr("仅预览前 500 行。")
          const text = maskSecrets(withoutAppNotes(result.text ?? ""))
          stage.append(el("pre", "", text || tr("无可预览的文字。")))
        }
      } catch (error) {
        if (!live()) return
        fail()
        if (action === "save") status.textContent = tr("无法确认文件已保存，请检查保存位置。")
        else if (action === "open") status.textContent = tr("无法用其他应用打开此文件，请检查文件类型和访问权限。")
        else if ((error instanceof Error ? error.message : error) === "session/artifact-private")
          status.textContent = tr("内容可能含凭据，已隐藏预览。")
      } finally {
        pending = undefined
        back.disabled = preview.disabled = openWith.disabled = save.disabled = false
      }
    }
    preview.onclick = () => run("preview")
    save.onclick = () => run("save")
    openWith.onclick = () => run("open")
  }

  if (selected) detail(...selected)
  else list()
  dialog.showModal()
  return dialog
}

export class Artifacts {
  readonly button = iconButton(tr("对话交付物"), Files)
  groups: TurnArtifacts[] = []
  private id = ""
  private scope = ""
  private partial = false
  private dialog?: HTMLDialogElement

  constructor() {
    this.button.classList.add("artifacts-button")
    this.button.hidden = true
    this.button.onclick = () => this.open()
  }

  suspend() {
    this.dialog?.close()
    this.dialog = undefined
    this.scope = ""
    this.button.hidden = true
  }

  private open(selected?: [TurnArtifacts, Artifact]) {
    if (!this.scope || !this.groups.length) return
    this.dialog?.close()
    this.dialog = review(this.id, this.scope, this.groups, this.partial, selected)
  }

  rebuild(root: HTMLElement, id: string, scope: string, partial: boolean) {
    this.suspend()
    this.id = id
    this.scope = scope
    this.partial = partial
    setIconTitle(this.button, tr("对话交付物"))
    for (const card of root.querySelectorAll(".artifact-card")) card.remove()
    if (!scope || !this.groups.length) return
    this.button.hidden = false
    let next = 0
    for (const row of root.querySelectorAll<HTMLElement>(".message[data-seq]")) {
      while (next < this.groups.length && this.groups[next].endSeq < Number(row.dataset.seq)) {
        row.before(this.card(this.groups[next++]))
      }
    }
    while (next < this.groups.length) root.append(this.card(this.groups[next++]))
  }

  finish(root: HTMLElement, groups: TurnArtifacts[]) {
    if (!this.scope) return
    for (const group of groups) {
      if (group.endSeq <= (this.groups.at(-1)?.endSeq ?? -1)) continue
      this.groups.push(group)
      this.button.hidden = false
      root.append(this.card(group))
    }
  }

  private card(group: TurnArtifacts) {
    const card = el("section", "artifact-card")
    const files = group.files ?? []
    const head = el("header")
    head.append(icon(Files, 16), el("strong", "", caption(group)), el("small", "", tr("{0} 个文件", files.length)))
    card.append(head)
    const tile = (file: Artifact) => fileRow(file, () => this.open([group, file]))
    card.append(...files.slice(0, 4).map(tile))
    if (files.length > 4) {
      const extra = el("div")
      extra.hidden = true
      const more = button(tr("全部 {0} 个文件", files.length), undefined, "artifact-more")
      more.setAttribute("aria-expanded", "false")
      more.onclick = () => {
        if (!extra.childElementCount) extra.append(...files.slice(4).map(tile))
        extra.hidden = !extra.hidden
        more.setAttribute("aria-expanded", String(!extra.hidden))
        more.textContent = extra.hidden ? tr("全部 {0} 个文件", files.length) : tr("收起")
      }
      card.append(extra, more)
    }
    return card
  }
}
