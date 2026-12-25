import { Events } from "@wailsio/runtime"
import { ChevronRight, RotateCcw } from "lucide"
import {
  DecideAutoResume,
  UnwatchAutoResume,
  WatchAutoResume,
} from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { AutoResumeDecision } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { requestID } from "./requestID"
import { locale, tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, errorText, icon, modal } from "./ui"
import "./autoResume.css"

type Item = { sessionId: string; title?: string; status: string; errorCode?: string }
type Report = { runId: string; startedAt: number; items: Item[] }
type Frame = { revision: string; view: { selectionLimit: number; items: Item[]; earlierRuns: Report[] } }
type Update = Frame | { done: true; error: boolean } | { view: null }

function note(item: Item) {
  switch (item.status) {
    case "queued":
      return tr("排队等待恢复")
    case "resuming":
      return tr("正在恢复")
    case "resumed":
      return item.errorCode === "SESSION_AUTO_RESUME_UNFLUSHED" ? tr("已恢复，续接消息尚未确认保存") : tr("已恢复")
    case "failed":
      return tr("恢复失败")
    default:
      return tr("未知状态")
  }
}

function failure(code: string) {
  if (code.includes("auto-resume/unsupported")) return tr("主机不支持提交恢复决定。")
  if (code.includes("auto-resume/refused")) return tr("主机拒绝了恢复决定。")
  if (code.includes("auto-resume/stale")) return tr("恢复列表已变更，请刷新后重新选择。")
  if (code === "read") return tr("无法读取恢复状态。")
  return tr("主机未确认结果，请刷新核对，勿重复提交。")
}

export class AutoResume {
  readonly root = el("div", "auto-resume")
  private id = ""
  private frame?: Frame
  private stop?: () => void
  private dialog?: HTMLDialogElement
  private chosen = new Set<string>()
  private problem = ""
  private waiting = ""
  private busy = false

  constructor(
    private open: (id: string) => void,
    private refresh: () => void,
  ) {
    this.root.setAttribute("aria-live", "polite")
    this.render()
  }

  reset(connected: boolean) {
    this.stop?.()
    this.stop = undefined
    this.id = ""
    this.frame = undefined
    this.problem = this.waiting = ""
    this.busy = false
    this.render()
    if (!connected) return
    const id = requestID()
    this.id = id
    const off = Events.On("auto-resume:" + id, ({ data }) => {
      if (this.id === id) this.receive(data)
    })
    const started = WatchAutoResume(id).catch(() => {
      if (this.id === id) this.receive({ done: true, error: true })
    })
    // Detach even when the host changed before the Wails call registered.
    this.stop = () => {
      off()
      void started.then(() => UnwatchAutoResume(id)).catch(() => {})
    }
  }

  relabel() {
    if (this.dialog) {
      this.dialog.setAttribute("aria-label", tr("恢复中断的任务"))
      this.dialog.querySelector("h2")!.textContent = tr("恢复中断的任务")
    }
    this.render()
  }

  private receive(data: Update) {
    const previous = this.frame?.view.items
    this.frame = "done" in data || !data.view ? undefined : data
    if ("done" in data && data.error) this.problem ||= "read"
    if (
      this.frame?.view.items.some(
        i => i.status === "resumed" && !previous?.some(p => p.sessionId === i.sessionId && p.status === "resumed"),
      )
    )
      this.refresh()
    this.render()
  }

  private async decide(frame: Frame, decision: AutoResumeDecision) {
    if (this.busy || this.frame !== frame || this.problem || this.waiting === frame.revision) return
    const owner = this.id
    this.busy = true
    this.waiting = frame.revision
    this.render()
    try {
      await DecideAutoResume(this.id, frame.revision, decision)
    } catch (error) {
      if (owner === this.id) this.problem = errorText(error) || "unconfirmed"
    } finally {
      if (owner === this.id) {
        this.busy = false
        this.render()
      }
    }
  }

  private render() {
    this.root.replaceChildren()
    const frame = this.frame
    const visible = frame && (frame.view.items.length || frame.view.earlierRuns.some(run => run.items.length))
    this.root.hidden = !visible && !this.problem
    if (!visible) {
      this.dialog?.close()
      this.dialog = undefined
    }
    const retry = () => {
      const b = button(failure(this.problem) + " " + tr("刷新"), RotateCcw, "problem")
      b.onclick = () => this.reset(true)
      return b
    }
    if (this.problem) this.root.append(retry())
    if (!frame || !visible) return
    const { items, earlierRuns, selectionLimit } = frame.view
    const awaiting = items.filter(i => i.status === "awaiting-decision").map(i => i.sessionId)
    const moving = items.filter(i => i.status === "queued" || i.status === "resuming").length
    const all = items.concat(earlierRuns.flatMap(r => r.items))
    const counts = (status: string) => all.filter(i => i.status === status).length
    const summary = awaiting.length
      ? tr("待恢复任务 · {0}", awaiting.length)
      : moving
        ? tr("正在恢复 · {0}", moving)
        : tr("已恢复 {0} · 失败 {1}", counts("resumed"), counts("failed"))
    const details = button(summary, RotateCcw, "recovery-summary")
    details.append(icon(ChevronRight, 15))
    details.onclick = () => {
      if (frame !== this.frame || this.dialog) return
      const dialog = modal(tr("恢复中断的任务"))
      dialog.classList.add("recovery-dialog")
      this.dialog = dialog
      dialog.addEventListener("close", () => {
        if (this.dialog === dialog) this.dialog = undefined
      })
      this.chosen = new Set(awaiting.slice(0, selectionLimit))
      this.render()
      dialog.showModal()
    }
    this.root.append(details)
    const blocked = this.busy || this.waiting === frame.revision || !!this.problem
    const clear = () => {
      const b = button(tr("清除恢复记录"))
      const dismiss = items.filter(i => i.status === "resumed" || i.status === "failed").map(i => i.sessionId)
      const acknowledge = earlierRuns.map(r => r.runId)
      b.disabled = blocked || moving > 0 || (!dismiss.length && !acknowledge.length)
      b.onclick = () => void this.decide(frame, { resume: [], dismiss, acknowledge })
      return b
    }
    const quick = awaiting.slice(0, selectionLimit)
    if (quick.length) {
      const b = button(tr("恢复前 {0} 项", quick.length))
      b.disabled = blocked
      b.onclick = () => void this.decide(frame, { resume: quick, dismiss: [] })
      this.root.append(b)
    } else if (!moving && !awaiting.length) this.root.append(clear())

    const dialog = this.dialog
    if (!dialog) return
    const list = el("div", "recovery-list")
    const actions = el("div", "actions")
    const chosen = new Set(awaiting.filter(id => this.chosen.has(id)).slice(0, selectionLimit))
    this.chosen = chosen
    const submit = button("", undefined, "primary")
    const update = () => {
      submit.textContent = tr("恢复选中项（{0}）", chosen.size)
      submit.disabled = blocked || chosen.size === 0
      for (const box of list.querySelectorAll("input"))
        box.disabled = blocked || (!box.checked && chosen.size >= selectionLimit)
    }
    const row = (item: Item, selectable = false) => {
      const title = maskSecrets(item.title || tr("未命名会话"))
      if (selectable) {
        const label = el("label")
        const box = el("input")
        box.type = "checkbox"
        box.checked = chosen.has(item.sessionId)
        box.onchange = () => {
          if (box.checked) chosen.add(item.sessionId)
          else chosen.delete(item.sessionId)
          update()
        }
        label.append(box, el("span", "", title))
        list.append(label)
        return
      }
      const text = el("div")
      const warn = item.status === "failed" || item.errorCode === "SESSION_AUTO_RESUME_UNFLUSHED"
      text.append(el("span", "", title), el("small", warn ? "problem" : "", note(item)))
      if (item.status === "resumed") {
        const b = button("")
        b.append(text, icon(ChevronRight))
        b.onclick = () => {
          if (frame !== this.frame) return
          dialog.close()
          this.open(item.sessionId)
        }
        list.append(b)
      } else list.append(text)
    }
    if (awaiting.length) {
      list.append(el("p", "", tr("最多选择 {0} 项。恢复选中项时，其余待恢复任务将被放弃。", selectionLimit)))
      for (const item of items) if (item.status === "awaiting-decision") row(item, true)
      const dismiss = button(tr("全部放弃"), undefined, "danger")
      dismiss.disabled = blocked
      dismiss.onclick = () => void this.decide(frame, { resume: [], dismiss: awaiting })
      submit.onclick = () =>
        void this.decide(frame, { resume: [...chosen], dismiss: awaiting.filter(id => !chosen.has(id)) })
      update()
      actions.append(dismiss, submit)
    } else actions.append(clear())
    for (const item of items) if (item.status !== "awaiting-decision") row(item)
    for (const run of earlierRuns) {
      if (!run.items.length) continue
      list.append(el("h3", "", tr("此前启动 · {0}", new Date(run.startedAt).toLocaleString(locale()))))
      for (const item of run.items) row(item)
    }
    const old = dialog.querySelector(".recovery-list")
    const top = old?.scrollTop || 0
    dialog.replaceChildren(dialog.firstElementChild!, list, actions)
    list.scrollTop = top
    if (this.problem) actions.prepend(retry())
    else if (this.waiting === frame.revision) actions.prepend(el("small", "", tr("等待主机更新…")))
  }
}
