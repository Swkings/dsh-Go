import { tr, locale } from "../i18n"
import { CalendarClock } from "lucide"
import { api, rpc } from "../api"
import { requestID } from "../requestID"
import type { Tool, ToolContext } from "../shell"
import { el, errorText, modal } from "../ui"
import { action, card, confirmAction, row } from "./common"
import { editSchedule, rule, type Schedule } from "./scheduleEditor"

const labels = {
  get active() {
    return tr("已开启")
  },
  get paused() {
    return tr("已暂停")
  },
  get ended() {
    return tr("已结束")
  },
  get inactive() {
    return tr("已结束")
  },
}
const dateText = (value: string) => new Date(value).toLocaleString(locale())
const taskName = (task: Schedule) => task.title || task.prompt.split("\n")[0]

interface Receipt {
  code?: string
  message?: string
  id?: string
  deleted?: boolean
}

async function call<T extends Receipt = Receipt>(method: string, request: Record<string, unknown>) {
  const result = await rpc<T>("schedule/" + method, { request })
  if (result.code) throw new Error(result.code + (result.message ? " · " + result.message : ""))
  return result
}

// A target task has an optimistic revision. A legacy task is compared against
// the stored record, which excludes the catalog's display-only fields.
async function change(task: Schedule, patch?: Record<string, unknown>) {
  const { id, sessionId, status, lastDelivery, ...expected } = task
  let result: Receipt
  if (task.target) {
    result = await call("edit", {
      id,
      expectedUpdatedAt: task.updatedAt ?? null,
      ...(!patch ? { action: "delete" } : { action: "update", patch }),
    })
    if (patch && result.id !== id) throw new Error(tr("主机未确认更新"))
  } else if (patch) {
    const { timing, ...fields } = patch
    result = await call("update", { id, sessionId, expected, ...fields, ...(timing ? { change: timing } : {}) })
  } else {
    result = await call("delete", { id, sessionId })
  }
  if (!patch && result.deleted !== true) throw new Error(tr("主机未确认删除"))
}

interface Delivery {
  deliveredAt: string
  prompt?: string
  targetSessionId?: string
}

function history(task: Schedule, ctx: ToolContext) {
  const dialog = modal(tr("投递记录"))
  const records = el("div", "tool-list")
  const error = el("p", "problem")
  const more = action(tr("加载更早记录"), read)
  let before: string | undefined
  async function read() {
    more.disabled = true
    error.textContent = ""
    try {
      const result = await call<
        Receipt & { records: Delivery[]; nextBefore?: string; earlierRecordsPruned?: boolean }
      >("history", {
        id: task.id,
        limit: 20,
        ...(!task.target && { sessionId: task.sessionId }),
        ...(before && { before }),
      })
      for (const delivery of result.records) {
        const entry = card(dateText(delivery.deliveredAt), delivery.prompt)
        const id = delivery.targetSessionId || task.sessionId
        if (id)
          entry.append(
            action(tr("打开会话"), () => {
              dialog.close()
              ctx.openSession(id)
            }),
          )
        records.append(entry)
      }
      if (!records.children.length) records.append(el("p", "muted", tr("还没有投递记录")))
      before = result.nextBefore
      if (!before && result.earlierRecordsPruned) records.append(el("p", "muted", tr("主机已清理部分早期记录")))
      more.hidden = !before
    } catch (e) {
      error.textContent = errorText(e)
    } finally {
      more.disabled = false
    }
  }
  dialog.append(records, error, more)
  dialog.showModal()
  void read()
}

export const schedules: Tool = {
  id: "schedules",
  get label() {
    return tr("定时计划")
  },
  icon: CalendarClock,
  requiresConnection: true,
  mount(root, ctx) {
    const filter = el("select")
    filter.setAttribute("aria-label", tr("计划状态"))
    filter.add(new Option(tr("全部计划"), ""))
    for (const state of ["active", "paused", "ended"] as const) filter.add(new Option(labels[state], state))
    const list = el("div", "tool-list")
    const create = action(
      tr("新建计划"),
      () =>
        editSchedule(undefined, async request => {
          const result = await call("create", request)
          if (!result.id) throw new Error(tr("主机未确认创建"))
          await refresh()
        }),
      "primary",
    )
    root.append(
      row(
        filter,
        action(tr("刷新"), () => refresh()),
        create,
      ),
      list,
    )
    let items: Schedule[] = []
    let version = 0
    async function refresh() {
      const current = ++version
      list.replaceChildren(el("p", "muted", tr("正在读取定时计划…")))
      filter.disabled = true
      try {
        const catalog = await rpc<Schedule[]>("schedule/catalog")
        if (current !== version) return
        items = catalog
        filter.disabled = false
        draw()
      } catch (e) {
        if (current === version) list.replaceChildren(el("p", "problem", errorText(e)))
      }
    }
    function draw() {
      list.replaceChildren()
      for (const task of items) {
        const state = task.status === "inactive" ? "ended" : task.status
        if (filter.value && filter.value !== state) continue
        const status = el("span", "task-state", labels[state])
        status.dataset.state = state
        const panel = el("article", "tool-card")
        panel.append(row(el("h3", "", taskName(task)), status), el("p", "muted", rule(task)))
        if (state === "active") panel.append(el("p", "muted", tr("下次投递 {0}", dateText(task.scheduledAt))))
        panel.append(el("p", "task-prompt", task.prompt))
        const edit = async (patch?: Record<string, unknown>) => {
          await change(task, patch)
          await refresh()
        }
        const buttons = row(action(tr("投递记录"), () => history(task, ctx)))
        if (state !== "ended") {
          buttons.append(action(tr("编辑"), () => editSchedule(task, edit)))
          if (task.target)
            buttons.append(
              action(state === "paused" ? tr("恢复计划") : tr("暂停"), () => edit({ active: state === "paused" })),
            )
        }
        if (task.target?.kind === "session" || task.sessionId) {
          buttons.append(action(tr("打开会话"), () => ctx.openSession(task.target?.sessionId || task.sessionId!)))
        }
        if (!task.executionActive) {
          buttons.append(
            action(tr("立即运行"), () =>
              confirmAction(tr("立即投递这条指令？"), task.prompt, async () => {
                if (task.target) await call("run", { id: task.id })
                else await api.send(task.sessionId!, task.prompt, requestID())
                await refresh()
              }),
            ),
          )
        }
        buttons.append(
          action(
            tr("删除"),
            () => confirmAction(tr("删除计划及投递记录？"), taskName(task), () => edit()),
            "danger",
          ),
        )
        panel.append(buttons)
        list.append(panel)
      }
      if (!list.children.length)
        list.append(el("p", "muted", items.length ? tr("没有符合条件的计划") : tr("还没有定时计划")))
    }
    filter.onchange = draw
    void refresh()
    return () => {
      version++
    }
  },
}
