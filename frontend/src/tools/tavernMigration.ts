import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { bookDrafts } from "./tavernBookDrafts"
import { bindingNotices } from "./tavernBindings"
import { System } from "@wailsio/runtime"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { MigrationPreview } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { el, errorText, notify } from "../ui"
import { card, row } from "./common"
import { tavernAction as action, tavernError } from "./tavernError"

function explain(error: unknown, format?: "codes-only") {
  const message = errorText(error)
  const errors: Record<string, string> = {
    "tavern/invalid-backup":
      import.meta.env.MODE === "ohos"
        ? tr("文件校验失败")
        : tr("未能校验备份或角色文件。请选择完整的酒馆备份或旧版数据目录。"),
    "tavern/invalid-legacy-database": tr("数据库版本不兼容、聊天分支损坏或缺少关联角色。请检查源文件。"),
    "tavern/pack-recovery": tr("本机玩法包库有未完成的写入。请先打开「玩法包」完成恢复，再重新预览。"),
    "tavern/migration-changed": tr("预览后数据发生了变化，请重新选择并核对。"),
    "tavern/close-old-client-or-export-backup": tr(
      "旧数据库仍有未合并的写入。请退出旧客户端或用旧版导出的 ZIP 迁移。",
    ),
    "tavern/invalid-lorebook": tr("无法解析世界书，请检查 JSON 文件。"),
  }
  return Object.entries(errors).find(([code]) => message.includes(code))?.[1] ?? tavernError(error, format)
}

function historyChoice(counts: HTMLElement, p: MigrationPreview) {
  if (!p.selectableDrafts) return
  const keep = el("input", "tavern-migration-history")
  keep.type = "checkbox"
  const choice = el("label", "tool-row")
  choice.append(keep, tr("保留 {0} 份角色草稿的变更历史", p.selectableDrafts))
  counts.append(
    choice,
    el(
      "p",
      "",
      tr(
        "勾选后，会在本机额外保存玩法声明与世界书的原始内容和变更，可能包含已删除或修改前的私密信息。导出玩法包时可按变更选择。",
      ),
    ),
    el("p", "muted", tr("默认只导入整稿。同一修订导入后不能补录历史。")),
  )
  return keep
}

function bindingChoice(counts: HTMLElement, p: MigrationPreview) {
  const bindings = p.bindings ?? 0
  const enabled = p.enabledBindings ?? 0
  const skipped = p.skippedBindings ?? 0
  if (!bindings && !skipped) return
  counts.append(
    el("p", "", tr("新增 {0} 条玩法包绑定，其中 {1} 条在旧版中已启用。", bindings, enabled)),
    el("p", "muted", tr("跳过 {0} 条重复或无法迁移的绑定。本机已有绑定的范围保持不变。", skipped)),
  )
  if (p.skippedAliases)
    counts.append(el("p", "muted", tr("有 {0} 个别名的目标未迁入，已跳过这些别名。", p.skippedAliases)))
  if (!bindings || !enabled) return
  const restore = el("input")
  restore.type = "checkbox"
  const choice = el("label", "tool-row")
  choice.append(restore, tr("沿用旧版的绑定启用状态"))
  counts.append(
    choice,
    el("p", "", tr("不勾选时，新导入的绑定全部停用。启用全局、角色或对话绑定可能影响已有对话。")),
    ...bindingNotices(),
  )
  return restore
}

export function migrateTavern(dialog: HTMLDialogElement, reload: () => Promise<void>) {
  const choices = el("fieldset", "tavern-library")
  const preview = el("div", "tool-list")
  preview.setAttribute("aria-live", "polite")
  const error = el("p", "problem")
  async function run(work: () => Promise<void>) {
    if (!dialog.open || choices.disabled) return
    choices.disabled = true
    error.textContent = ""
    try {
      await work()
    } catch (e) {
      preview.replaceChildren()
      error.textContent = explain(e, "codes-only")
    } finally {
      choices.disabled = false
    }
  }
  const select = (archive: boolean) =>
    action(archive ? tr("选择备份 ZIP") : tr("选择旧目录"), () =>
      run(async () => {
        preview.replaceChildren(el("p", "muted", tr("正在校验文件和聊天分支…")))
        const p = await service.TavernPreviewMigration(archive)
        preview.replaceChildren()
        if (!p || !dialog.open) return
        const counts = card(
          tr("导入预览 · 数据库 v{0}", p.version),
          tr(
            "新增 {0} 个角色、{1} 本世界书、{2} 段对话。共 {3} 条消息，含 {4} 条候选。跳过 {5} 个已有项目。",
            p.cards,
            p.books,
            p.chats,
            p.messages,
            p.alternatives,
            p.skipped,
          ),
        )
        preview.append(counts)
        counts.append(el("p", "muted", tr("新增 {0} 个预设、{1} 个人设。", p.presets, p.personas)))
        counts.append(el("p", "muted", tr("新增 {0} 个全局变量。同名变量保留本机值。", p.globals)))
        if (p.directorMemories)
          counts.append(
            el("p", "", tr("随对话导入 {0} 条导演记忆。默认关闭，可在各对话的「导演」中单独开启。", p.directorMemories)),
          )
        if (p.packs > 0)
          counts.append(el("p", "", tr("新增 {0} 个玩法包版本。保留已移除状态，不自动启用或创建角色。", p.packs)))
        if (p.regexes > 0)
          counts.append(
            el("p", "", tr("新增 {0} 条正则规则。规则可能修改消息显示或发送给模型的内容。", p.regexes)),
          )
        if (p.globals > 0)
          counts.append(
            el("p", "", tr("所有酒馆对话中的宏都能读取全局变量。发送消息时，变量值可能随提示词发给模型。")),
          )
        const bookCount = p.bookDrafts ?? 0
        if (bookCount)
          counts.append(
            el("p", "", tr("新增 {0} 份独立世界书草稿。可在「世界书草稿」中另存为新书。", bookCount)),
          )
        if (p.drafts && p.drafts > bookCount)
          counts.append(
            el(
              "p",
              "",
              tr(
                "新增 {0} 份角色草稿。旧稿可能含私密声明和世界书原文，可在角色设定中选择草稿。当前角色卡和世界书保持不变。",
                p.drafts - bookCount,
              ),
            ),
          )
        if (p.skippedDrafts)
          counts.append(el("p", "muted", tr("跳过 {0} 份重复、没有可导出内容或暂不支持的草稿。", p.skippedDrafts)))
        const restore = bindingChoice(counts, p)
        const keep = historyChoice(counts, p)
        const additions = [
          p.cards,
          p.books,
          p.chats,
          p.presets,
          p.personas,
          p.globals,
          p.regexes,
          p.packs,
          p.bindings,
          p.drafts,
        ]
        if (!additions.some(Boolean)) {
          counts.append(el("p", "", tr("没有新内容可导入。")))
          return
        }
        preview.append(
          action(
            tr("确认导入"),
            () =>
              run(async () => {
                if (!preview.contains(counts)) return
                dialog.oncancel = e => e.preventDefault()
                const close = dialog.querySelector("header button") as HTMLButtonElement
                close.disabled = true
                try {
                  if (keep?.checked)
                    await service.TavernConfirmMigrationWithHistory(p.id, restore?.checked === true, true)
                  else if (restore?.checked) await service.TavernConfirmMigrationBindings(p.id)
                  else await service.TavernConfirmMigration(p.id)
                } finally {
                  dialog.oncancel = null
                  close.disabled = false
                }
                if (!dialog.open) return
                dialog.close()
                await reload()
                notify(tr("旧版酒馆数据已导入"))
              }),
            "primary",
          ),
        )
      }),
    )
  const sources = row(select(true))
  if (!System.IsMobile()) sources.append(select(false))
  choices.append(sources, preview, bookDrafts(dialog))
  dialog.append(
    el(
      "p",
      "",
      import.meta.env.MODE === "ohos"
        ? tr("请选择旧版酒馆导出的 ZIP 备份。")
        : tr("请选择旧版导出的备份，或退出旧客户端后选择含 tavern.sqlite3 的酒馆目录。"),
    ),
    el(
      "p",
      "muted",
      tr(
        "导入角色、对话及分支、世界书、预设、人设、全局变量、正则规则、玩法包及其绑定、角色草稿和独立世界书草稿。跳过模型连接配置、连接密钥和已导入的项目。原文件保持不变。",
      ),
    ),
    choices,
    error,
  )
  dialog.showModal()
}

export async function worldBooks(
  dialog: HTMLDialogElement,
  cardID: string,
  chatID: string,
  saved: () => Promise<void>,
) {
  const list = el("div", "tool-list")
  const error = el("p", "problem")
  const controls = el("fieldset", "tavern-library")
  let copied = ""
  async function refresh(work?: () => Promise<unknown>) {
    if (!dialog.open) return
    controls.disabled = true
    error.textContent = ""
    try {
      if (work) await work()
      if (!dialog.open) return
      const books = await service.TavernBooks(cardID, chatID)
      if (!dialog.open) return
      list.replaceChildren()
      if (!books?.length)
        list.append(el("p", "muted", tr("当前没有世界书。可导入 SillyTavern 世界书 JSON。")))
      const names = new Map<string, number>()
      for (const book of books ?? []) {
        const name = maskSecrets(book.name).trim()
        names.set(name, (names.get(name) ?? 0) + 1)
      }
      for (const [index, book] of (books ?? []).entries()) {
        const name = maskSecrets(book.name).trim()
        const item = card(
          name && names.get(name) === 1
            ? name
            : [name, tr("世界书 {0} · {1} 条", index + 1, book.entries)].filter(Boolean).join(" · "),
          tr(
            "{0} · {1} 条 · {2}",
            book.embedded ? tr("角色内置") : tr("本地"),
            book.entries,
            book.active ? tr("已启用") : tr("未启用"),
          ),
        )
        if (book.id === copied && !book.active)
          item.append(el("p", "muted", tr("已另存为未启用的新书，共 {0} 条。", book.entries)))
        item.append(
          row(
            action(
              book.active ? tr("停用") : tr("启用"),
              () =>
                refresh(async () => {
                  await service.TavernUseBook(cardID, chatID, book.id, !book.active)
                  await saved()
                }),
              book.active ? "" : "primary",
            ),
            action(tr("导出 JSON"), async () => {
              if (dialog.open && (await service.TavernExportBook(cardID, book.id))) notify(tr("已导出世界书"))
            }),
          ),
        )
        list.append(item)
      }
    } catch (e) {
      error.textContent = explain(e)
    } finally {
      controls.disabled = false
    }
  }
  controls.append(
    row(action(tr("导入世界书"), () => refresh(() => service.TavernImportBook()))),
    bookDrafts(dialog, id => {
      copied = id
      return refresh()
    }),
    list,
  )
  dialog.append(
    el(
      "p",
      "muted",
      tr("开关仅作用于当前对话。发送时，模型会收到启用的常驻条目和关键词命中的内容。不会执行脚本。"),
    ),
    error,
    controls,
  )
  dialog.showModal()
  await refresh()
}
