import { History } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { StateEdit, StateSnapshot } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import { showRuns } from "./tavernRuns"
import { maskStateFields, stateFields, type StateField } from "./tavernStateFields"
import { parseStateJSON, stateJSON } from "./tavernStateJSON"
import "./tavernState.css"

// An imported diagnostic or receipt may contain a private value or rule expression.
function issueText(code: unknown) {
  switch (code) {
    case "state-protected":
      return tr("此对话含受保护的内容，无法查看或修改状态。")
    case "gameplay_state_unavailable":
      return tr("无法读取这段对话原先使用的玩法配置。")
    case "empty-path":
      return tr("这段对话还没有消息。")
    case "permission":
    case "derived":
      return tr("角色卡不允许手动修改此项。")
    case "value_type":
      return tr("值的类型与角色卡要求不符。")
    case "value_missing":
    case "value_required":
      return tr("缺少必填的状态值。")
    case "legacy-pointer":
      return tr("找不到要修改的变量路径。")
    case "message-variables-shape":
    case "legacy-variables-shape":
    case "state_version":
      return tr("当前版本无法读取这份状态数据。")
  }
  if (typeof code === "string" && /^runtime[-_]/.test(code)) return tr("当前版本无法读取这份状态数据。")
  if (typeof code === "string" && code.startsWith("value_")) return tr("状态值不符合角色卡的限制。")
  return tr("请检查角色卡的状态定义和规则。")
}

function feedback(panel: HTMLElement, state: StateSnapshot, result?: StateEdit) {
  const codes = [...(state.issues ?? []), ...(result?.issues ?? [])].map(item => issueText(item?.code))
  for (const message of new Set(codes)) panel.append(el("p", "problem", message))
  if (result?.applied && result.receipts?.some(r => Array.isArray(r?.clamps) && r.clamps.length))
    panel.append(el("p", "", tr("部分值已按角色卡限制调整，请核对保存结果。")))
  for (const effect of state.effects ?? []) {
    const kind = effect?.type
    if (kind !== "notice" && kind !== "prompt" && kind !== "event") continue
    const label = kind === "notice" ? tr("规则通知") : kind === "prompt" ? tr("规则提示词") : tr("规则事件")
    const note = el("p", "tavern-state-effect", label)
    if (!state.hiddenPaths?.length && kind !== "event" && typeof effect?.text === "string")
      note.append(" · ", maskSecrets(effect.text))
    panel.append(note)
  }
}

export function showState(dialog: HTMLDialogElement, cardID: string, id: string, saved: () => Promise<void>) {
  const body = el("section", "tavern-state-body")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const expand = new Set<string>()
  dialog.classList.add("tavern-state")
  dialog.append(status, body)
  dialog.showModal()

  function screen(...items: HTMLElement[]) {
    status.textContent = ""
    body.replaceChildren(...items)
    dialog.scrollTop = 0
  }

  function failed(error: unknown) {
    if (!dialog.open) return
    const retry = button(tr("刷新"))
    retry.onclick = read
    const code = error instanceof Error ? error.message : String(error)
    const message = /^tavern\/[a-z-]+$/.test(code) ? tavernError(code) : tr("酒馆操作失败，请检查数据后重试。")
    screen(el("p", "problem", message), row(retry))
  }

  function display(state: StateSnapshot, result?: StateEdit) {
    if (!dialog.open) return
    const panel = el("section", "tavern-state-body")
    const preview = !state.valueExists && state.initialValuesAvailable
    const meta = row(el("strong", "", state.legacy ? tr("局部变量") : tr("角色卡状态")))
    if (!state.writable) meta.append(el("small", "", tr("只读")))
    if (state.canAutomate) {
      const toggle = button(
        state.automaticEnabled ? tr("关闭自动更新") : tr("开启自动更新"),
        undefined,
        "tavern-state-auto",
      )
      toggle.onclick = async () => {
        if (!dialog.open || !body.contains(toggle)) return
        screen()
        status.textContent = tr("正在处理…")
        try {
          const next = await service.TavernSetStateEnabled(cardID, id, state.revision, !state.automaticEnabled)
          await saved()
          display(next)
        } catch (e) {
          failed(e)
        }
      }
      meta.append(toggle)
    } else if (!state.legacy && state.initialized)
      meta.append(el("small", "", state.automaticEnabled ? tr("自动更新已开启") : tr("自动更新已关闭")))
    const runs = button(tr("后台记录"), History, "tavern-runs-open")
    runs.onclick = () => {
      if (!dialog.open || !body.contains(runs)) return
      const log = el("section", "tavern-state-body")
      screen(log)
      showRuns(dialog, log, cardID, id, () => {
        screen(panel)
        runs.focus()
      })
    }
    meta.append(runs)
    panel.append(meta)
    if (state.canAutomate)
      panel.append(
        el(
          "p",
          "",
          tr(
            "开启后，当前模型可收到角色卡定义的公开状态摘要、规则提示和允许模型写入的字段。回复正常完成后，酒馆会处理模型发出的 update_state 调用（如有），并执行角色卡的声明式规则。不额外调用模型，也不运行脚本。",
          ),
        ),
      )
    if (preview) panel.append(el("p", "", tr("以下是初始值预览，尚未写入对话。")))
    else if (state.valueExists) panel.append(el("p", "", tr("状态保存在当前消息上，切换分支时会跟随分支变化。")))
    else if (!state.issues?.length) panel.append(el("p", "", tr("暂无状态记录。")))
    if (state.valueExists || preview || (state.legacy && state.writable)) {
      const value = state.valueJSON ? parseStateJSON(state.valueJSON) : state.values
      panel.append(stateFields(state, value, expand, item => inspect(item, state, panel)))
    }
    feedback(panel, state, result)
    screen(panel)
    if (result) {
      if (!result.applied) panel.prepend(el("p", "problem", tr("更改未生效，已保留原值。")))
      else status.textContent = result.changed ? tr("状态已保存。") : tr("值没有变化。")
    }
  }

  function inspect(item: StateField, state: StateSnapshot, panel: HTMLElement) {
    const { path, title, value } = item
    const string = typeof value === "string"
    const raw = string ? value : stateJSON(value, 2)
    const previewJSON = (value: unknown) => maskSecrets(stateJSON(maskStateFields(value), 2))
    const visible = item.sensitive ? "••••••" : string ? maskSecrets(raw) : previewJSON(value)
    const back = button(tr("返回列表"))
    back.onclick = () => screen(panel)
    const actions = row(back)
    const heading = el("strong", "", title)
    screen(heading, el("pre", "tavern-state-current", visible), actions)
    if (!state.writable) return
    const edit = button(tr("编辑"), undefined, "tavern-state-edit")
    actions.append(edit)
    edit.onclick = () => {
      const input = el("textarea", "tavern-state-input")
      input.spellcheck = false
      input.autocomplete = "off"
      input.setAttribute("aria-label", title)
      const masked = item.sensitive || visible !== raw
      if (!masked) input.value = raw
      const cancel = button(tr("取消"))
      cancel.onclick = () => screen(panel)
      const review = button(tr("核对更改"), undefined, "primary tavern-state-review")
      if (masked) {
        review.disabled = true
        input.oninput = () => {
          review.disabled = !input.value
        }
      }
      const hint = string ? tr("按原文保存，数字和布尔值也会保留为文字。") : tr("请输入有效的 JSON 值。")
      const problem = el("p", "problem")
      problem.setAttribute("role", "alert")
      const editor = el("section", "tavern-state-body")
      editor.append(heading, el("p", "", hint))
      if (masked) editor.append(el("p", "", tr("原文含疑似敏感信息。要替换整段内容，请重新输入。")))
      editor.append(input, problem, row(cancel, review))
      screen(editor)
      input.focus()
      review.onclick = () => {
        const json = string ? JSON.stringify(input.value) : input.value
        try {
          // Pass the original JSON token stream so a large integer isn't rounded on the way to Go.
          JSON.parse(json)
        } catch {
          problem.textContent = tr("请输入有效的 JSON 值。")
          input.focus()
          return
        }
        problem.textContent = ""
        const confirm = button(tr("确认保存"), undefined, "primary tavern-state-confirm")
        const again = button(tr("返回"))
        again.onclick = () => {
          screen(editor)
          input.focus()
        }
        screen(
          el("strong", "", title),
          el(
            "p",
            "",
            state.legacy
              ? tr("将替换当前消息上的局部变量值。")
              : tr("保存后会执行角色卡规则，可能同时改变其他状态。"),
          ),
          el("pre", "", item.sensitive ? "••••••" : string ? maskSecrets(json) : previewJSON(parseStateJSON(json))),
          row(again, confirm),
        )
        again.focus()
        confirm.onclick = async () => {
          if (!dialog.open || !body.contains(confirm)) return
          screen()
          status.textContent = tr("正在处理…")
          try {
            const result = await service.TavernSetStateValue(cardID, id, state.revision, path, json)
            if (result.applied && result.changed) await saved()
            display(result.snapshot, result)
          } catch (e) {
            failed(e)
          }
        }
      }
    }
  }

  async function read() {
    screen()
    status.textContent = tr("正在加载…")
    try {
      display(await service.TavernState(cardID, id))
    } catch (e) {
      failed(e)
    }
  }
  void read()
}
