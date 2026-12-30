import { tr } from "../i18n"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Branch, Card, Message } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { confirmDeletion } from "./tavernActions"
import { el, notify } from "../ui"
import { tavernAction, tavernError } from "./tavernError"
import { action, field, row } from "./common"

function area(label: string, initial = "") {
  const text = el("textarea")
  text.placeholder = label
  text.value = initial
  text.setAttribute("aria-label", label)
  return text
}

export function cardForm(dialog: HTMLElement, card?: Card) {
  const name = field(tr("角色名称"), "text", card?.name)
  const description = area(tr("角色设定"), card?.description)
  const greeting = area(tr("开场白，可用 {{user}} 和 {{char}}"), card?.first_mes)
  const nickname = field(tr("昵称"), "text", card?.nickname)
  const personality = area(tr("性格"), card?.personality)
  const scenario = area(tr("场景"), card?.scenario)
  const examples = area(tr("对话示例"), card?.mes_example)
  const system = area(tr("系统提示词"), card?.system_prompt)
  const after = area(tr("历史消息后的指令"), card?.post_history_instructions)
  const alternatives = el("div")
  function add(text = "") {
    const input = area(tr("备选开场白"), text)
    const entry = row(
      input,
      action(tr("移除"), () => entry.remove()),
    )
    alternatives.append(entry)
  }
  for (const text of card?.alternate_greetings ?? []) add(text)
  dialog.classList.add("tavern-editor")
  dialog.append(name, description, greeting)
  if (card) {
    dialog.append(
      alternatives,
      action(tr("添加备选开场白"), () => add()),
      el("p", "muted", tr("开场白修改只影响新建对话。")),
      nickname,
      personality,
      scenario,
      examples,
      system,
      after,
    )
  }
  return {
    name,
    read() {
      if (!name.value.trim()) {
        name.focus()
        return
      }
      return {
        name: name.value.trim(),
        nickname: nickname.value,
        description: description.value,
        personality: personality.value,
        scenario: scenario.value,
        first_mes: greeting.value,
        alternate_greetings: [...alternatives.querySelectorAll("textarea")].map(input => input.value),
        mes_example: examples.value,
        system_prompt: system.value,
        post_history_instructions: after.value,
      }
    },
  }
}

export function editCard(dialog: HTMLDialogElement, done: (card: Card) => void, card?: Card) {
  const { name, read } = cardForm(dialog, card)
  const error = el("p", "problem")
  const save = action(
    tr("保存角色"),
    async () => {
      if (!dialog.open) return
      const values = read()
      if (!values) return
      try {
        if (card) {
          await service.TavernUpdateCard({ ...card, ...values })
          if (dialog.open) done(card)
        } else {
          const created = await service.TavernCreateCard(values.name, values.description, values.first_mes)
          if (dialog.open) done(created)
        }
        dialog.close()
      } catch (e) {
        error.textContent = tavernError(e)
      }
    },
    "primary",
  )
  dialog.append(error, row(save))
  dialog.showModal()
  name.focus()
}

type Change = (node: number, operation: string, text: string) => Promise<void>

export function branches(
  openDialog: (title: string) => HTMLDialogElement,
  branch: Branch,
  item: Message,
  change: Change,
  generate: (node: number, mode?: "continue") => void,
  read?: HTMLButtonElement,
) {
  const options = branch.choices ?? []
  const selected = options.find(entry => entry.node === branch.node)
  function editor(op: string, title: string, value: string) {
    const dialog = openDialog(title)
    dialog.classList.add("tavern-editor")
    const input = area(title, value)
    const error = el("p", "problem")
    const save = action(
      tr("保存"),
      async () => {
        if (!dialog.open) return
        try {
          await change(branch.node, op, input.value)
          dialog.close()
        } catch (e) {
          error.textContent = tavernError(e)
        }
      },
      "primary",
    )
    dialog.append(input, error, save)
    dialog.showModal()
    input.focus()
  }

  const controls = el("details", "tavern-branches")
  const title = selected?.label || tr("消息操作")
  const bar = row()
  controls.append(
    el("summary", "muted", options.length > 1 ? tr("{0} · {1} 个分支", title, options.length) : title),
    bar,
  )
  if (options.length > 1) {
    const paths = el("select")
    paths.setAttribute("aria-label", tr("切换分支"))
    for (const [i, entry] of options.entries()) {
      paths.add(new Option(i + 1 + " · " + (entry.label || entry.preview), String(entry.node)))
    }
    paths.value = String(branch.node)
    const error = el("p", "problem")
    paths.onchange = async () => {
      try {
        paths.disabled = true
        await change(Number(paths.value), "select", "")
      } catch (e) {
        paths.value = String(branch.node)
        error.textContent = tavernError(e)
      } finally {
        paths.disabled = false
      }
    }
    controls.insertBefore(paths, bar)
    controls.append(error)
  }
  if (read) bar.append(read)
  bar.append(
    action(tr("编辑"), () => editor("edit", tr("编辑此消息"), item.content)),
    action(tr("新分支"), () => editor("branch", tr("从这里开始新分支"), item.content)),
    action(tr("命名"), () => editor("name", tr("分支名称"), selected?.label || "")),
    tavernAction(
      tr("隐藏消息"),
      async () => {
        await change(branch.node, "hide", "")
        notify(tr("消息已隐藏，可在分支树中恢复。"))
      },
      "tavern-hide",
    ),
  )
  if (item.role === "assistant" && !branch.narrator)
    bar.append(
      action(tr("重新生成"), () => generate(branch.node)),
      action(tr("续写"), () => generate(branch.node, "continue")),
    )
  function remove(label: string, subtree: boolean) {
    return action(
      label,
      () =>
        confirmDeletion(openDialog(label), subtree, () =>
          change(branch.node, subtree ? "deleteFrom" : "delete", ""),
        ),
      "danger",
    )
  }
  bar.append(remove(tr("仅删此条"), false), remove(tr("从此删除"), true))
  return controls
}
