import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  BookInfo,
  Card,
  PackAuthorDraft,
  PackDraftRequest,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field, row } from "./common"
import { authorCopies } from "./tavernAuthorCopies"
import { authorHistory } from "./tavernAuthorHistory"
import { tavernError } from "./tavernError"
import type { CastShelf } from "./tavernPackCast"
import "./tavernPacks.css"

function choice(input: HTMLInputElement, text: string) {
  input.type = "checkbox"
  const label = el("label", "tool-row")
  label.append(input, el("span", "", text))
  return label
}

function sourceState(books: BookInfo[] | null | undefined, draft?: PackAuthorDraft) {
  return {
    draft,
    books: books ?? [],
    selected: new Set<string>(),
    root: false,
    paths: "",
    history: undefined as ReturnType<typeof authorHistory> | undefined,
  }
}

export function packDraft(dialog: HTMLDialogElement, card: Card, update: CastShelf) {
  const name = maskSecrets(card.name)
  const pack = field(tr("玩法包标识"), "text", name === card.name ? name.trim() : "")
  const version = field(tr("版本"), "text", "1")
  const packLabel = el("label", "tool-row", pack.placeholder)
  const versionLabel = el("label", "tool-row", version.placeholder)
  packLabel.append(pack)
  versionLabel.append(version)
  const root = el("input", "tavern-pack-draft-root")
  const rootLabel = choice(root, tr("用整个状态定义生成补丁"))
  const pathHint = el("p", "", tr("路径只决定为哪些状态字段生成补丁，不会删减导出的声明。"))
  const paths = el("textarea", "tavern-pack-draft-paths")
  paths.placeholder = "/hp\n/items"
  paths.spellcheck = false
  const pathLabel = el("label", "tool-list", tr("状态路径，每行一条 JSON 指针"))
  pathLabel.append(paths)
  const books = el("section", "tool-list")
  const bookTitle = el("h3", "", tr("独立世界书"))
  const source = el("select", "tavern-pack-draft-source")
  const scope = el("p", "muted")
  const history = el("div")
  const warning = el("p")
  const currentCard = sourceState(null)
  let selection = currentCard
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
  const copies = authorCopies(dialog, fields, card, update, book => currentCard.books.push(book))
  const exportFields = el("div", "tool-list")
  exportFields.append(warning, packLabel, versionLabel, rootLabel, pathLabel, pathHint, bookTitle, books)
  const actions = row(preview, save)
  let reviewed: { request: PackDraftRequest; previewId: string } | undefined
  let revision = 0

  function select(next: ReturnType<typeof sourceState>) {
    selection.root = root.checked
    selection.paths = paths.value
    selection = next
    root.checked = next.root
    paths.value = next.paths
    scope.textContent = next.draft?.multiple
      ? tr("当前角色是这份多角色草稿的主卡。其他角色卡不会随玩法包导出。")
      : ""
    if (next.draft?.changeOptions !== undefined)
      next.history ??= authorHistory(next.draft, () => select(selection), changed)
    if (next.history) {
      if (!history.contains(next.history.panel)) history.replaceChildren(next.history.panel)
    } else history.replaceChildren()
    history.hidden = !next.history
    const explicit = next.history?.explicit
    exportFields.hidden = actions.hidden = !explicit && next.draft?.hasDefinition === false && !next.books.length
    warning.textContent = explicit
      ? tr(
          "基线和部分变更可能重新包含已删除或修改前的私密信息，分享前请检查文件。变更选择仅用于导出，另存角色或世界书请切回整稿。",
        )
      : next.draft
        ? tr("仅使用该修订保存的内容。完整玩法声明（如有）和所选世界书原文可能含有私密信息，分享前请检查文件。")
        : tr("导出会保留已保存角色卡的完整 dshgo 声明和所选世界书原文，可能含有私密内容。分享前请检查文件。")
    const bookChoice = copies.select(
      explicit ? undefined : next.draft,
      source.options[source.selectedIndex]?.text ?? "",
    )
    books.replaceChildren()
    if (explicit && next.books.length)
      books.append(el("p", "muted", tr("世界书序号与整稿一致。请另行勾选要导出的书，条目数以预览为准。")))
    for (const [i, book] of next.books.entries()) {
      const input = el("input", "tavern-pack-draft-book")
      input.checked = next.selected.has(book.id)
      input.onchange = () => {
        if (input.checked) next.selected.add(book.id)
        else next.selected.delete(book.id)
        changed()
      }
      const title = maskSecrets(book.name).trim()
      const count = tr("世界书 {0} · {1} 条", i + 1, book.entries)
      const label = explicit ? tr("世界书 {0}", i + 1) : title ? count + " · " + title : count
      books.append(bookChoice(choice(input, label), book.id, label))
    }
    if (!next.books.length) books.append(el("p", "", tr("暂无独立世界书。")))
    changed()
  }

  function changed() {
    revision++
    reviewed = undefined
    save.disabled = findings.hidden = true
    findings.replaceChildren()
    problem.textContent = selection.history?.problem() ?? ""
    // hasDefinition and book names describe the full draft only.
    const booksOnly = !selection.history?.explicit && selection.draft?.hasDefinition === false
    rootLabel.hidden = pathLabel.hidden = pathHint.hidden = booksOnly
    paths.disabled = root.checked || booksOnly
    const empty = booksOnly && !selection.selected.size
    status.textContent = exportFields.hidden
      ? tr("这份旧稿没有可导出的玩法声明或世界书。")
      : empty
        ? tr("这份旧稿没有玩法声明，请至少选择一本世界书。")
        : ""
    preview.disabled = !!problem.textContent || empty || !pack.value.trim() || !version.value.trim()
  }
  pack.oninput = version.oninput = paths.oninput = root.onchange = changed

  preview.onclick = async () => {
    if (!dialog.open || fields.disabled) return
    changed()
    if (preview.disabled) return
    const current = revision
    const { draft, books, selected, history } = selection
    const numbers = history?.explicit ? history.numbers() : undefined
    const roots = root.checked ? [""] : paths.value.split("\n").filter(Boolean)
    const request: PackDraftRequest = {
      cardId: card.id,
      packId: pack.value.trim(),
      packVersion: version.value.trim(),
      schemaRoots: numbers === undefined && draft?.hasDefinition === false ? [] : roots,
      bookIds: books.filter(book => selected.has(book.id)).map(book => book.id),
      ...(draft && { draftId: draft.id, draftRevision: draft.revision }),
      ...(numbers && { selectChanges: true, changeNumbers: numbers }),
    }
    preview.disabled = true
    status.textContent = tr("正在加载…")
    try {
      const result = await service.TavernPreviewPackDraft(request)
      if (!dialog.open || current !== revision) return
      if (numbers && (result.appliedChanges !== numbers.length || !result.previewId))
        throw new Error("tavern/pack-draft-selection")
      if (!result.hasDefinition && !result.resources) throw new Error("tavern/pack-draft-empty")
      if (numbers)
        findings.append(
          el(
            "p",
            "",
            numbers.length ? tr("已核对 {0} 项变更", result.appliedChanges) : tr("原始基线（不含变更）"),
          ),
        )
      findings.append(
        el("strong", "", result.hasDefinition ? tr("包含角色的玩法声明") : tr("仅包含世界书")),
        el("p", "", tr("世界书 {0} 本 · 条目 {1} 条", result.resources, result.entries)),
      )
      if (result.issues?.includes("schema_roots_required"))
        findings.append(el("p", "", tr("已保留状态定义。未选状态路径，不会生成状态补丁。")))
      if (result.issues?.length)
        findings.append(
          el(
            "p",
            "",
            history
              ? tr("预览发现 {0} 个问题。", result.issues.length)
              : tr("问题码 · {0}", maskSecrets(result.issues.join(" · "))),
          ),
        )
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
      currentCard.books = [...(sources ?? [])]
      const options = [currentCard]
      if (drafts?.length) {
        const label = el("label", "tool-list", tr("导出来源"))
        source.append(el("option", "", tr("当前角色卡")))
        for (const item of drafts) {
          const date = new Date(item.updatedAt)
          const text = tr(
            "旧稿 {0} · 修订 {1} · {2} 项变更 · {3} 本世界书",
            options.length,
            item.revision,
            item.changes,
            item.books?.length ?? 0,
          )
          const suffix = Number.isNaN(date.valueOf()) ? "" : " · " + date.toLocaleString(locale())
          source.append(el("option", "", (item.multiple ? tr("多角色") + " · " : "") + text + suffix))
          options.push(sourceState(item.books, item))
        }
        source.onchange = () => select(options[source.selectedIndex])
        label.append(source)
        fields.append(label)
      }
      select(options[0])
      retry.remove()
      fields.append(
        scope,
        history,
        copies.cardActions,
        copies.result,
        exportFields,
        findings,
        status,
        problem,
        actions,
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
