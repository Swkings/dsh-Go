import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Card, CardDraft, Character } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { el, notify } from "../ui"
import { action, row } from "./common"
import { cardForm } from "./tavernEditor"
import { tavernError } from "./tavernError"

const labels = translatedLabels({
  name: "角色名称",
  description: "角色设定",
  nickname: "昵称",
  personality: "性格",
  scenario: "场景",
  first_mes: "开场白，可用 {{user}} 和 {{char}}",
  alternate_greetings: "备选开场白",
  mes_example: "对话示例",
  system_prompt: "系统提示词",
  post_history_instructions: "历史消息后的指令",
})

function value(card: Card, key: string) {
  const raw = card[key as keyof Card]
  return (
    maskSecrets(Array.isArray(raw) ? raw.map((text, i) => `${i + 1}. ${text}`).join("\n") : String(raw ?? "")) ||
    "—"
  )
}

export function cardDrafts(dialog: HTMLDialogElement, cardID: string, refresh: (shelf: Character[]) => void) {
  const body = el("fieldset", "tavern-library tavern-card-drafts")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  dialog.append(body, problem)
  dialog.showModal()

  async function run(work: () => Promise<void>) {
    if (!dialog.open || body.disabled) return
    body.disabled = true
    problem.textContent = ""
    try {
      await work()
    } catch (e) {
      problem.textContent = tavernError(e)
    } finally {
      body.disabled = false
    }
  }

  function choose(label: string, work: () => Promise<void>, style = "") {
    return action(label, () => run(work), style)
  }

  async function list() {
    const drafts = await service.TavernCardDrafts(cardID)
    if (!dialog.open) return
    body.replaceChildren(
      el("p", "muted", tr("草稿单独保存在本机。应用前可以逐项核对，删除角色也会删除其草稿。")),
      choose(tr("新建角色草稿"), async () => edit(await service.TavernOpenCardDraft(cardID, "")), "primary"),
    )
    for (const item of drafts ?? []) {
      const open = choose(maskSecrets(item.name), async () =>
        review(await service.TavernOpenCardDraft(cardID, item.id)),
      )
      body.append(
        row(
          open,
          el(
            "small",
            "muted",
            tr("修订 {0} · {1}", item.revision, new Date(item.updatedAt).toLocaleString(locale())),
          ),
        ),
      )
    }
  }

  function edit(draft: CardDraft) {
    if (!dialog.open) return
    const form = el("div")
    const { name, read } = cardForm(form, draft.proposed)
    const save = choose(
      tr("保存草稿并核对"),
      async () => {
        const values = read()
        if (!values) return
        const saved = await service.TavernSaveCardDraft(draft.id, draft.revision, draft.source, {
          ...draft.proposed,
          ...values,
        })
        review(saved)
      },
      "primary",
    )
    body.replaceChildren(
      form,
      row(
        save,
        action(tr("取消"), () => (draft.id ? review(draft) : void run(list))),
      ),
    )
    queueMicrotask(() => name.focus())
  }

  function confirm(detail: string, submit: string, back: () => void, work: () => Promise<void>) {
    body.replaceChildren(el("p", "", detail), row(action(tr("取消"), back), choose(submit, work, "danger")))
  }

  function review(draft: CardDraft, selected = new Set(draft.changes)) {
    if (!dialog.open) return
    const { id, revision, current, proposed, base } = draft
    const reload = () => review(draft, selected)
    const remove = action(
      tr("删除"),
      () =>
        confirm(tr("删除这份草稿？原角色卡和对话会保留。"), tr("确认删除"), reload, async () => {
          await service.TavernDeleteCardDraft(cardID, id, revision)
          await list()
        }),
      "danger",
    )
    body.replaceChildren(row(choose(tr("返回"), list), el("strong", "", maskSecrets(proposed.name)), remove))
    if (current)
      body.append(el("p", "", tr("原卡已更改。按当前角色卡继续会保留草稿修改的字段，其他字段改用当前值。")))
    const keys = current
      ? Object.keys(labels).filter(key => selected.has(key) || value(base, key) !== value(current, key))
      : (draft.changes ?? [])
    const publish = (asNew: boolean) => {
      const title = asNew ? tr("另存为新角色") : tr("应用到原卡")
      const detail = asNew
        ? tr("将所选变更另存为独立角色，保留卡内资源，不复制对话和授权。")
        : tr("将所选变更应用到当前角色卡，现有对话记录保持不变。")
      confirm(detail, title, reload, async () => {
        const result = await service.TavernApplyCardDraft(cardID, id, revision, [...selected], asNew)
        // Once the write returned, retry only the readback, never another copy.
        const check = async () => {
          const shelf = await service.TavernShelf()
          if (!shelf?.some(item => item.card.id === result.id)) throw new Error("tavern/storage")
          if (!dialog.open) return
          refresh(shelf)
          dialog.close()
          notify(tr("已保存角色 {0}", maskSecrets(result.name)))
        }
        body.replaceChildren(choose(tr("刷新"), check))
        await check()
      })
      for (const key of selected) body.append(el("p", "muted", labels[key]))
    }
    const apply = action(tr("应用到原卡"), () => publish(false), "primary")
    const copy = action(tr("另存为新角色"), () => publish(true))
    const sync = () => {
      apply.disabled = copy.disabled = !selected.size
    }
    for (const key of keys) {
      const entry = el("section", "tool-card")
      const label = el("label", "tool-row")
      if (!current) {
        const box = el("input")
        box.type = "checkbox"
        box.checked = selected.has(key)
        box.onchange = () => {
          if (box.checked) selected.add(key)
          else selected.delete(key)
          sync()
        }
        label.append(box)
      }
      label.append(el("strong", "", labels[key]))
      entry.append(label)
      const show = (title: string, card: Card) =>
        entry.append(el("small", "muted", title), el("p", "", value(card, key)))
      show(tr("草稿基线"), base)
      if (current) show(tr("当前角色卡"), current)
      if (!current || selected.has(key)) show(tr("草稿"), proposed)
      body.append(entry)
    }
    sync()
    if (current) {
      body.append(
        choose(tr("按当前角色卡继续"), async () => {
          review(await service.TavernRebaseCardDraft(cardID, id, revision, draft.currentSource!))
        }),
      )
    } else {
      if (!keys.length) body.append(el("p", "muted", tr("没有可应用的变更。")))
      body.append(
        row(
          action(tr("继续编辑"), () => edit(draft)),
          apply,
          copy,
        ),
      )
    }
  }

  body.append(choose(tr("重试"), list))
  void run(list)
}
