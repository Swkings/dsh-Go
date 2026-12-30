import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Chat, Script, ScriptResult } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import type { scriptListener, ScriptPreview } from "./tavernScriptListener"
import { scriptGroupPicker, scriptSource, type ScriptGroup } from "./tavernScriptGroup"
import { openScriptPanel } from "./tavernScriptPanel"
import { tavernError } from "./tavernError"
import "./tavernScripts.css"

const issueLabels = translatedLabels({
  shapeMismatch: "脚本列表格式无效",
  missingScriptId: "缺少脚本标识",
  ambiguousName: "脚本标识重复",
  nativeRuntimeSkipped: "已由内置预设引擎处理",
})

export function showScripts(
  dialog: HTMLDialogElement,
  cardID: string,
  chat: Chat,
  draft: HTMLTextAreaElement,
  listener: ReturnType<typeof scriptListener>,
  saved: () => Promise<void>,
  preview?: ScriptPreview,
) {
  const { id } = chat
  const last = chat.messages?.at(-1)
  const sources = [
    ["global", tr("全局脚本")],
    ["preset", tr("当前预设")],
    ["character", tr("当前角色")],
  ]
  const body = el("section", "tavern-script-body")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const list = el("div", "tavern-script-body")
  dialog.classList.add("tavern-scripts")
  dialog.append(status, body)
  dialog.showModal()

  function show(...items: HTMLElement[]) {
    body.replaceChildren(...items)
    dialog.scrollTop = 0
  }

  function failed(error: unknown) {
    if (!dialog.open) return
    status.textContent = ""
    const refresh = button(tr("刷新"))
    refresh.onclick = read
    show(el("p", "problem", tavernError(error)), row(refresh))
  }

  function back(label: string, refresh = false) {
    const b = button(label)
    b.onclick = () => {
      if (refresh) return read()
      status.textContent = ""
      show(list)
    }
    return b
  }

  function outputOf({ echoes, input }: ScriptResult, actions: HTMLElement, title?: string) {
    const output = el("div", "tavern-script-result")
    if (title) output.append(el("strong", "", title))
    for (const echo of echoes ?? []) output.append(el("pre", "tavern-script-echo", maskSecrets(echo)))
    if (input != null) {
      const text = maskSecrets(input)
      output.append(el("strong", "", "/setinput"), el("pre", "tavern-script-input", text))
      const apply = button(
        !text ? tr("清空草稿") : draft.value ? tr("替换现有草稿") : tr("填入草稿"),
        undefined,
        "tavern-script-apply",
      )
      apply.onclick = () => {
        if (!dialog.open || !body.contains(apply)) return
        draft.value = text
        dialog.close()
        draft.focus()
        draft.setSelectionRange(text.length, text.length)
      }
      if (title) output.append(apply)
      else actions.append(apply)
    }
    return output
  }

  function result(value: ScriptPreview, consumed: boolean, panel?: HTMLElement) {
    if (Array.isArray(value)) {
      const failed = value.some(item => item.error)
      status.textContent = failed
        ? tr("部分脚本未完成，请查看结果。")
        : value.some(item => item.result.changed) ? tr("运行完成，已保存局部变量。") : tr("运行完成。")
      const actions = row(back(tr("返回列表"), true))
      const outputs = value.map(({ title, result, error, skipped }) => {
        if (!error && !skipped) return outputOf(result, actions, title)
        const output = el("div", "tavern-script-result")
        output.append(el("strong", "", title), error
          ? el("p", "problem", tavernError(new Error(error)))
          : el("p", "muted", tr("未监听本次事件，保留监听。")))
        return output
      })
      show(...outputs, actions)
      return
    }
    status.textContent = value.changed ? tr("运行完成，已保存局部变量。") : tr("运行完成。")
    const actions = row()
    if (!panel) actions.append(back(tr("返回列表"), value.changed || consumed))
    const output = outputOf(value, actions)
    if (panel) show(panel, output, actions)
    else show(output, actions)
  }

  function review(
    script: Script,
    title: string,
    source: string,
    label: string,
    action: { button: string } | { delivery: "scriptReply" | "scriptSent"; original: string; group?: ScriptGroup } | { panel: true },
  ) {
    const check = el("section", "tavern-script-review")
    const confirm = button(
      "panel" in action ? tr("允许并打开面板") : tr("允许并运行一次"),
      undefined,
      "primary tavern-script-confirm",
    )
    const cancel = back(tr("取消"))
    const group = "delivery" in action ? action.group : undefined
    check.append(
      el("strong", "", label),
      el(
        "p",
        "",
        "delivery" in action
          ? tr(
              "脚本可读取本分支的可见消息原文并读写局部变量，可能影响后续提示词。默认只运行一次。/echo 显示文本，/setinput 生成草稿预览，不会自动发送。",
            )
          : "panel" in action
            ? tr(
                "脚本会立即运行，能读取本分支的可见消息和读写局部变量。面板保留脚本状态，每次按按钮前仍需确认。关闭或离开后释放，已保存的变量会保留。不会自动处理消息。",
              )
            : tr(
                "仅授权此版本运行一次。脚本可以读取当前分支的可见消息、读写局部变量，可能影响后续提示词。/echo 显示文本，/setinput 生成草稿预览。不会自动发送消息。",
              ),
      ),
      el("p", "", tr("脚本还可读取当前对话的本地标识、当前人设名和单聊角色名。没有可见消息时不提供对话标识。")),
    )
    let state: ReturnType<typeof listener.review> | undefined
    if ("delivery" in action) {
      const { original, delivery } = action
      const sent = delivery === "scriptSent"
      const text = maskSecrets(original)
      state = listener.review(dialog, cardID, chat, script.digest, source + " · " + title, sent, confirm, group)
      check.append(
        ...state.options,
        state.detail,
        state.note,
        el("strong", "", sent ? tr("刚写入的消息原文") : tr("刚收到的回复原文")),
      )
      if (text !== original)
        check.append(
          el(
            "p",
            "problem",
            sent
              ? tr("预览已遮挡疑似敏感信息。脚本可以读取消息原文。")
              : tr("预览已遮挡疑似敏感信息。脚本可以读取回复原文。"),
          ),
        )
      check.append(el("pre", "tavern-script-reply", text))
    }
    for (const choice of group?.choices ?? [{ script, source, title }]) {
      check.append(
        el("strong", "", choice.source + " · " + choice.title),
        el("small", "tavern-script-digest", tr("内容摘要 · {0}", choice.script.digest)),
        scriptSource(choice.script),
      )
    }
    check.append(row(cancel, confirm))
    confirm.onclick = async () => {
      if (!dialog.open || !body.contains(confirm) || document.hidden) return
      if (!group && !state?.keep.checked) listener.stop()
      show()
      status.textContent = tr("正在运行…")
      if ("panel" in action)
        return openScriptPanel(dialog, cardID, id, script.digest, source + " · " + title, {
          saved,
          failed,
          show,
          status,
          render: (value, panel) => result(value, true, panel),
        })
      try {
        let next: ScriptResult
        if ("button" in action) {
          next = await service.TavernRunScript(cardID, id, script.digest, action.button)
        } else {
          const { delivery } = action
          const receipt = chat[delivery]
          if (!receipt) return read()
          delete chat[delivery]
          if (state && (group || state.keep.checked)) {
            const response = await state.run(receipt)
            if (dialog.open) {
              if (!response) {
                status.textContent = tr("已取消")
                return show(row(back(tr("返回列表"), true)))
              }
              result(response.result, true)
              if (!state.keep.checked) return
              status.textContent +=
                " " +
                (!response.retained
                  ? tr("没有后续消息监听，已释放脚本。")
                  : state.automatic.checked
                    ? tr("本次在前台时自动处理后续消息")
                    : tr("已保留监听，下次仍需确认。"))
            }
            return
          }
          const run = delivery === "scriptSent" ? service.TavernRunSentScript : service.TavernRunReplyScript
          next = await run(cardID, id, script.digest, receipt)
        }
        if (next.changed) await saved()
        if (dialog.open) result(next, "delivery" in action)
      } catch (e) {
        failed(e)
      }
    }
    show(check)
    cancel.focus({ preventScroll: true })
  }

  function entry(script: Script, source: string, picker: ReturnType<typeof scriptGroupPicker>) {
    const card = el("article", "tavern-script-entry")
    const title = maskSecrets(script.name).trim() || tr("未命名脚本")
    const run = button(tr("运行脚本"), undefined, "tavern-script-run")
    run.onclick = () => review(script, title, source, run.textContent, { button: "" })
    card.append(row(el("strong", "", title), run))
    if (script.info) card.append(el("p", "", maskSecrets(script.info)))
    if (last?.content.trim()) {
      const narrated = chat.branches?.at(-1)?.narrator
      if (chat.scriptSent && script.sentAvailable && (last.role === "user" || narrated)) {
        const sent = button(tr("处理刚写入的消息"), undefined, "tavern-script-sent")
        sent.onclick = () =>
          review(script, title, source, sent.textContent, { delivery: "scriptSent", original: last.content })
        card.append(sent)
        picker.add(card, { script, source, title })
      } else if (chat.scriptReply && script.replyAvailable && last.role === "assistant" && !narrated) {
        const receive = button(tr("处理刚收到的回复"), undefined, "tavern-script-receive")
        receive.onclick = () =>
          review(script, title, source, receive.textContent, { delivery: "scriptReply", original: last.content })
        card.append(receive)
        picker.add(card, { script, source, title })
      }
    }
    if (script.buttonsEnabled) {
      const actions = row()
      for (const { name, visible } of script.buttons ?? []) {
        if (!visible || !name.trim()) continue
        const trigger = button(tr("助手按钮 · {0}", maskSecrets(name)), undefined, "tavern-script-button")
        trigger.onclick = () => review(script, title, source, trigger.textContent, { button: name })
        actions.append(trigger)
      }
      if (actions.childElementCount) {
        const open = button(tr("打开脚本面板"), undefined, "tavern-script-panel-open")
        open.onclick = () => review(script, title, source, open.textContent, { panel: true })
        card.append(actions, open)
      }
    }
    return card
  }

  async function read() {
    show()
    status.textContent = tr("正在加载…")
    try {
      const { scripts, issues } = await service.TavernChatScripts(cardID, id)
      if (!dialog.open) return
      status.textContent = tr("脚本不会自动运行。选择脚本或助手按钮后，可先查看源码和权限。")
      list.replaceChildren()
      const picker = scriptGroupPicker(list, listener.continuations(chat), group => {
        const { script, title, source } = group.choices[0]
        const sent = !!chat.scriptSent
        review(script, title, source, sent ? tr("处理刚写入的消息") : tr("处理刚收到的回复"), {
          delivery: sent ? "scriptSent" : "scriptReply",
          original: last!.content,
          group,
        })
      })
      for (const [source, label] of sources) {
        const group = el("section", "tavern-script-group")
        group.dataset.source = source
        group.append(el("h3", "", label))
        for (const script of scripts ?? []) {
          if (script.source === source) group.append(entry(script, label, picker))
        }
        for (const issue of issues ?? []) {
          if (issue.source === source) {
            const reason = issueLabels[issue.code] ?? maskSecrets(issue.code)
            const text = tr("已跳过 · {0}（{1}）", maskSecrets(issue.path), reason)
            group.append(el("p", "problem", text))
          }
        }
        if (group.childElementCount > 1) list.append(group)
      }
      picker.mount()
      if (!list.childElementCount) list.append(el("p", "", tr("当前对话没有可用脚本。")))
      show(list)
    } catch (e) {
      failed(e)
    }
  }
  if (preview) result(preview, true)
  else void read()
}
