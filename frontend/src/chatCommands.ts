import { api } from "./api"
import { tr, translatedLabels } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, errorText, modal } from "./ui"

const failures = translatedLabels({
  "dsh/command-unavailable": "未能加载主机指令。请稍后重试。",
  "dsh/command-unrecognized": "没有这个指令",
  "dsh/command-rejected": "主机拒绝了此指令。",
  "dsh/command-busy": "会话正在处理另一项操作，请稍后重试。",
  "dsh/compact-remote-unsupported": "当前远程连接不支持压缩对话。",
  "dsh/disconnected": "主机已断开，请重新连接。",
})

export function confirmCommand(name: string, line: string) {
  if (!["permission", "feedback"].includes(name) || !/\s/.test(line.trim())) return line
  // The Host records feedback separately, even when command/run omits its arguments.
  const reviewed = maskSecrets(line.trim())
  const dialog = modal(name === "permission" ? tr("更改当前会话权限？") : tr("通过主机提交反馈？"))
  const cancel = button(tr("取消"))
  const confirm = button(tr("确定"), undefined, "primary")
  cancel.onclick = () => dialog.close()
  confirm.onclick = () => dialog.close("confirmed")
  const actions = el("div", "actions")
  actions.append(cancel, confirm)
  dialog.append(el("pre", "", reviewed), actions)
  const result = new Promise<string>(resolve => {
    dialog.addEventListener("close", () => resolve(dialog.returnValue === "confirmed" ? reviewed : ""), {
      once: true,
    })
  })
  dialog.showModal()
  return result
}

export async function executeCommand(id: string, scope: string, line: string) {
  try {
    return await api.executeCommand(id, scope, line.trim())
  } catch (e) {
    // Commands have no replay-safe request ID. Never fall through to a prompt.
    throw new Error(failures[errorText(e)] || tr("主机未确认操作结果。请刷新核对，不要重复提交。"))
  }
}
