import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Chat, Script, ScriptResult } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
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
  saved: () => Promise<void>,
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

  function result({ echoes, input, changed }: ScriptResult, received: boolean) {
    const output = el("div", "tavern-script-result")
    status.textContent = changed ? tr("运行完成，已保存局部变量。") : tr("运行完成。")
    for (const echo of echoes ?? []) output.append(el("pre", "tavern-script-echo", maskSecrets(echo)))
    // The digest also covers the branch. A variable write invalidates the whole catalog.
    const actions = row(back(tr("返回列表"), changed || received))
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
      actions.append(apply)
    }
    show(output, actions)
  }

  function review(script: Script, title: string, source: string, event: string, reply?: string) {
    const received = reply !== undefined
    const check = el("section", "tavern-script-review")
    const confirm = button(tr("允许并运行一次"), undefined, "primary tavern-script-confirm")
    const cancel = back(tr("取消"))
    const sourceText = maskSecrets(script.content)
    check.append(
      el("strong", "", source + " · " + title),
      el(
        "strong",
        "",
        received ? tr("处理刚收到的回复") : event ? tr("助手按钮 · {0}", maskSecrets(event)) : tr("运行脚本"),
      ),
      el("small", "tavern-script-digest", tr("内容摘要 · {0}", script.digest)),
      el(
        "p",
        "",
        tr(
          "仅授权此版本运行一次。脚本可以读取当前分支的可见消息、读写局部变量，可能影响后续提示词。/echo 显示文本，/setinput 生成草稿预览。不会自动发送消息。",
        ),
      ),
    )
    if (received) {
      const text = maskSecrets(reply)
      check.append(
        el(
          "p",
          "",
          tr("执行脚本和就绪回调后，将触发一次 MESSAGE_RECEIVED。此回复仅可交给一个脚本，失败后也不能重试。"),
        ),
        el("strong", "", tr("刚收到的回复原文")),
      )
      if (text !== reply) check.append(el("p", "problem", tr("预览已遮挡疑似敏感信息。脚本可以读取回复原文。")))
      check.append(el("pre", "tavern-script-reply", text))
    }
    check.append(el("strong", "", tr("源码预览")))
    if (sourceText !== script.content)
      check.append(el("p", "problem", tr("预览已遮挡疑似敏感信息。确认后将运行原始脚本。")))
    check.append(el("pre", "tavern-script-source", sourceText), row(cancel, confirm))
    confirm.onclick = async () => {
      if (!dialog.open || !body.contains(confirm)) return
      const receipt = received ? chat.scriptReply : undefined
      if (received && !receipt) return
      if (received) delete chat.scriptReply
      show()
      status.textContent = tr("正在运行…")
      try {
        const next = receipt
          ? await service.TavernRunReplyScript(cardID, id, script.digest, receipt)
          : await service.TavernRunScript(cardID, id, script.digest, event)
        if (next.changed) await saved()
        if (dialog.open) result(next, received)
      } catch (e) {
        failed(e)
      }
    }
    show(check)
    cancel.focus({ preventScroll: true })
  }

  function entry(script: Script, source: string) {
    const card = el("article", "tavern-script-entry")
    const title = maskSecrets(script.name).trim() || tr("未命名脚本")
    const run = button(tr("运行脚本"), undefined, "tavern-script-run")
    run.onclick = () => review(script, title, source, "")
    card.append(row(el("strong", "", title), run))
    if (script.info) card.append(el("p", "", maskSecrets(script.info)))
    if (
      chat.scriptReply &&
      script.replyAvailable &&
      !chat.group &&
      last?.role === "assistant" &&
      last.content.trim()
    ) {
      const receive = button(tr("处理刚收到的回复"), undefined, "tavern-script-receive")
      receive.onclick = () => review(script, title, source, "", last.content)
      card.append(row(receive))
    }
    if (script.buttonsEnabled) {
      const actions = row()
      for (const { name, visible } of script.buttons ?? []) {
        if (!visible || !name.trim()) continue
        const trigger = button(tr("助手按钮 · {0}", maskSecrets(name)), undefined, "tavern-script-button")
        trigger.onclick = () => review(script, title, source, name)
        actions.append(trigger)
      }
      if (actions.childElementCount) card.append(actions)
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
      for (const [source, label] of sources) {
        const group = el("section", "tavern-script-group")
        group.dataset.source = source
        group.append(el("h3", "", label))
        for (const script of scripts ?? []) {
          if (script.source === source) group.append(entry(script, label))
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
      if (!list.childElementCount) list.append(el("p", "", tr("当前对话没有可用脚本。")))
      show(list)
    } catch (e) {
      failed(e)
    }
  }
  void read()
}
