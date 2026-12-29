import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { AgentRun } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr, translatedLabels } from "../i18n"
import { button, el } from "../ui"
import { row } from "./common"
import { runAudit } from "./tavernRunAudit"

const labels = translatedLabels({
  "state.user": "你改的",
  "state.tool": "模型改的",
  "state.tool_batch": "模型改的",
  "state.rules": "卡的规则",
  "state.terminal": "回合中断",
  "director.success": "导演",
  "director.tick": "导演",
  "director.failure": "导演没成",
  "director.secret_failure": "导演没成",
  "director.event": "卡事件",
  "director.event_apply": "卡事件",
  "story.rules": "剧情",
  "director.secret_proposal": "秘密",
  "director.secret_bind": "秘密",
})

function entry(run: AgentRun, format: Intl.DateTimeFormat) {
  const item = el("li")
  const failed = !run.committed || run.kind === "director.failure" || run.kind === "director.secret_failure"
  const heading = row(el("strong", failed ? "problem" : "", labels[run.kind] ?? tr("其他")))
  const at = new Date(run.at)
  if (Number.isFinite(at.getTime())) {
    const time = el("time", "muted", format.format(at))
    time.dateTime = at.toISOString()
    heading.append(time)
  }
  const branch = !run.node ? tr("未关联消息或消息已删除") : run.current ? tr("当前分支") : tr("其他分支")
  const summary = [branch]
  if (!run.committed) summary.push(tr("未提交"))
  if (run.changes) summary.push(tr("变更 {0} 项", run.changes))
  if (run.issues) summary.push(tr("问题 {0} 项", run.issues))
  if (run.effects) summary.push(tr("效果 {0} 项", run.effects))
  if (run.accepted) summary.push(tr("接受 {0} 项", run.accepted))
  if (run.rejected) summary.push(tr("拒绝 {0} 项", run.rejected))
  item.append(heading, el("p", "", summary.join(" · ")))
  const audit = runAudit(run)
  if (audit) item.append(audit)
  return item
}

export function showRuns(
  dialog: HTMLDialogElement,
  panel: HTMLElement,
  cardID: string,
  id: string,
  back: () => void,
) {
  const previous = button(tr("返回"), undefined, "tavern-runs-back")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const list = el("ol", "tavern-runs-list")
  list.setAttribute("aria-label", tr("后台记录"))
  list.tabIndex = 0
  panel.append(
    row(el("strong", "", tr("后台记录")), previous),
    el("p", "", tr("显示本对话所有分支最近 100 条记录的只读摘要，最新的排在前面。")),
    status,
    list,
  )
  const active = () => dialog.open && panel.isConnected
  let pending: ReturnType<typeof service.TavernAgentRuns> | undefined
  const cancel = () => void pending?.cancel?.()
  previous.onclick = () => {
    if (!active()) return
    dialog.removeEventListener("close", cancel)
    cancel()
    back()
  }
  previous.focus()

  async function load() {
    if (!active() || pending) return
    status.textContent = tr("正在加载…")
    dialog.addEventListener("close", cancel, { once: true })
    try {
      const runs = await (pending = service.TavernAgentRuns(cardID, id))
      if (!active()) return
      if (!runs?.length) {
        status.textContent = tr("还没有记录。修改状态或运行导演后，记录会显示在这里。")
        return
      }
      const format = new Intl.DateTimeFormat(locale(), { dateStyle: "short", timeStyle: "medium" })
      list.replaceChildren(...runs.map(run => entry(run, format)))
      status.textContent = ""
    } catch {
      if (!active()) return
      const retry = button(tr("重试"))
      retry.onclick = () => {
        retry.remove()
        void load()
      }
      status.textContent = tr("无法读取后台记录。")
      status.after(retry)
    } finally {
      pending = undefined
      dialog.removeEventListener("close", cancel)
    }
  }
  void load()
}
