import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Card,
  PackAuthorDraft,
  PackDraftRequest,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field, row } from "./common"
import { tavernError } from "./tavernError"
import "./tavernPacks.css"

function choice(input: HTMLInputElement, text: string) {
  input.type = "checkbox"
  const label = el("label", "tool-row")
  label.append(input, el("span", "", text))
  return label
}

export function packDraft(dialog: HTMLDialogElement, card: Card) {
  const name = maskSecrets(card.name)
  const pack = field(tr("玩法包标识"), "text", name === card.name ? name.trim() : "")
  const version = field(tr("版本"), "text", "1")
  const packLabel = el("label", "tool-row", pack.placeholder)
  const versionLabel = el("label", "tool-row", version.placeholder)
  packLabel.append(pack)
  versionLabel.append(version)
  const root = el("input", "tavern-pack-draft-root")
  const paths = el("textarea", "tavern-pack-draft-paths")
  paths.placeholder = "/hp\n/items"
  paths.spellcheck = false
  const pathLabel = el("label", "tool-list", tr("状态路径，每行一条 JSON 指针"))
  pathLabel.append(paths)
  const books = el("section", "tool-list")
  const bookTitle = el("h3", "", tr("独立世界书"))
  const source = el("select", "tavern-pack-draft-source")
  const warning = el("p")
  let draft: PackAuthorDraft | undefined
  const selected = new Map<string, HTMLInputElement>()
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const findings = el("section", "tavern-pack-resource tavern-pack-draft-findings")
  findings.setAttribute("aria-live", "polite")
  const retry = button(tr("重试"))
  const preview = button(tr("预览"), undefined, "tavern-pack-draft-preview")
  const save = button(tr("确认导出"), undefined, "primary tavern-pack-draft-save")
  const fields = el("fieldset", "tavern-library")
  let reviewed: { request: PackDraftRequest; previewId: string } | undefined
  let revision = 0

  function changed() {
    revision++
    reviewed = undefined
    save.disabled = findings.hidden = true
    findings.replaceChildren()
    problem.textContent = status.textContent = ""
    paths.disabled = root.checked
    books.hidden = bookTitle.hidden = !!draft
    warning.textContent = draft
      ? tr("导出使用该修订的完整玩法声明，不含当前角色卡和世界书。声明可能含有私密内容，分享前请检查文件。")
      : tr("导出会保留已保存角色卡的完整 dshgo 声明和所选世界书原文，可能含有私密内容。分享前请检查文件。")
    preview.disabled = !pack.value.trim() || !version.value.trim()
  }
  pack.oninput = version.oninput = paths.oninput = root.onchange = changed

  preview.onclick = async () => {
    if (!dialog.open || fields.disabled) return
    changed()
    const current = revision
    const request: PackDraftRequest = {
      cardId: card.id,
      packId: pack.value.trim(),
      packVersion: version.value.trim(),
      schemaRoots: root.checked ? [""] : paths.value.split("\n").filter(Boolean),
      bookIds: draft ? [] : [...selected].filter(([, box]) => box.checked).map(([id]) => id),
      ...(draft && { draftId: draft.id, draftRevision: draft.revision }),
    }
    preview.disabled = true
    status.textContent = tr("正在加载…")
    try {
      const result = await service.TavernPreviewPackDraft(request)
      if (!dialog.open || current !== revision) return
      if (!result.hasDefinition && !result.resources) throw new Error("tavern/pack-draft-empty")
      findings.append(
        el("strong", "", result.hasDefinition ? tr("包含角色的玩法声明") : tr("仅包含世界书")),
        el("p", "", tr("世界书 {0} 本 · 条目 {1} 条", result.resources, result.entries)),
      )
      if (result.issues?.includes("schema_roots_required"))
        findings.append(el("p", "", tr("已保留状态定义。未选状态路径，不会生成状态补丁。")))
      if (result.issues?.length)
        findings.append(el("p", "", tr("问题码 · {0}", maskSecrets(result.issues.join(" · ")))))
      reviewed = { request, previewId: result.previewId }
      save.disabled = findings.hidden = false
    } catch (error) {
      if (dialog.open && current === revision) problem.textContent = tavernError(error, "codes-only")
    } finally {
      if (dialog.open && current === revision) {
        status.textContent = ""
        preview.disabled = false
      }
    }
  }

  save.onclick = async () => {
    if (!reviewed || fields.disabled || !dialog.open) return
    fields.disabled = true
    status.textContent = tr("正在导出 · {0}", ".dshpack")
    try {
      const saved = await service.TavernExportPackDraft(reviewed.request, reviewed.previewId)
      if (!dialog.open) return
      if (saved) changed()
      status.textContent = saved ? tr("已导出 .dshpack，可在「玩法包」中导入。") : tr("已取消。")
    } catch (error) {
      if (!dialog.open) return
      changed()
      problem.textContent = tavernError(error, "codes-only")
    } finally {
      fields.disabled = false
    }
  }

  async function load() {
    retry.hidden = true
    problem.textContent = ""
    status.textContent = tr("正在加载…")
    try {
      const [sources, drafts] = await Promise.all([
        service.TavernPackDraftSources(card.id),
        service.TavernPackAuthorDrafts(card.id),
      ])
      if (!dialog.open) return
      fields.append(el("strong", "", name))
      if (drafts?.length) {
        const label = el("label", "tool-list", tr("玩法声明来源"))
        source.append(el("option", "", tr("当前角色卡")))
        for (const item of drafts) {
          const date = new Date(item.updatedAt).toLocaleString(locale())
          source.append(
            el("option", "", tr("旧稿 · 修订 {0} · {1} 项变更 · {2}", item.revision, item.changes, date)),
          )
        }
        source.onchange = () => {
          draft = drafts[source.selectedIndex - 1]
          changed()
        }
        label.append(source)
        fields.append(label)
      }
      for (const book of sources ?? []) {
        const input = el("input", "tavern-pack-draft-book")
        selected.set(book.id, input)
        input.onchange = changed
        books.append(choice(input, tr("{0} · {1} 条", maskSecrets(book.name), book.entries)))
      }
      if (!selected.size) books.append(el("p", "", tr("暂无独立世界书。")))
      changed()
      retry.remove()
      fields.append(
        warning,
        packLabel,
        versionLabel,
        choice(root, tr("用整个状态定义生成补丁")),
        pathLabel,
        el("p", "", tr("路径只决定为哪些状态字段生成补丁，不会删减导出的声明。")),
        bookTitle,
        books,
        findings,
        status,
        problem,
        row(preview, save),
      )
      dialog.append(fields)
    } catch (error) {
      if (!dialog.open) return
      status.textContent = ""
      problem.textContent = tavernError(error, "codes-only")
      retry.hidden = false
    }
  }
  retry.onclick = load
  dialog.classList.add("tavern-packs", "tavern-pack-draft")
  dialog.append(status, problem, retry)
  dialog.showModal()
  void load()
}
