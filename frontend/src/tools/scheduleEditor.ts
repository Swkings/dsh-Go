import { tr, locale } from "../i18n"
import { api } from "../api"
import { el, errorText, modal } from "../ui"
import { action, field, row } from "./common"

type Kind = "at" | "after" | "every" | "daily" | "weekly" | "cron" | "rrule"
export interface Schedule {
  id: string
  title: string
  prompt: string
  status: "active" | "paused" | "ended" | "inactive"
  kind: Kind
  scheduledAt: string
  sessionId?: string
  target?: { kind: "new_once" | "new" | "session"; sessionId?: string }
  updatedAt?: string
  lastDelivery?: { targetSessionId: string; deliveredAt: string }
  executionActive?: boolean
  time?: string
  timeZone?: string
  weekdays?: number[]
  everySeconds?: number
  afterSeconds?: number
  expression?: string
  rrule?: string
}

const kinds: Record<Kind, string> = {
  get at() {
    return tr("指定日期")
  },
  get after() {
    return tr("延时一次")
  },
  get every() {
    return tr("固定间隔")
  },
  get daily() {
    return tr("每天")
  },
  get weekly() {
    return tr("每周")
  },
  cron: "Cron",
  rrule: "RRULE",
}

export function rule(s: Schedule) {
  if (s.kind === "every") return tr("每 {0} 秒", s.everySeconds)
  if (s.kind === "after") return tr("{0} 秒后", s.afterSeconds)
  if (s.kind === "rrule") return s.rrule
  const days = s.weekdays
    ?.map(n =>
      new Intl.DateTimeFormat(locale(), { weekday: "short", timeZone: "UTC" }).format(Date.UTC(2024, 0, n)),
    )
    .join(", ")
  return [kinds[s.kind], days, s.time, s.expression, s.timeZone].filter(Boolean).join(" ")
}

function label(text: string, input: HTMLElement) {
  const container = el("label", "", text)
  container.append(input)
  return container
}

function timingPicker(original?: Schedule) {
  const select = el("select")
  const params = row()
  if (original) select.add(new Option(tr("保留原定时间"), ""))
  for (const [kind, name] of Object.entries(kinds)) select.add(new Option(name, kind))
  const date = field(tr("日期"), "date")
  const time = field(tr("时间"), "time", original?.time || "09:00")
  time.step = "any"
  const zone = field(tr("时区"), "text", original?.timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone)
  const days = field(tr("周几"), "text", original?.weekdays?.join(",") || "1,2,3,4,5")
  const seconds = field(tr("秒数"), "number", String(original?.everySeconds ?? original?.afterSeconds ?? 3600))
  const cron = field(tr("Cron 表达式"), "text", original?.expression || "0 9 * * 1-5")
  const rrule = el("textarea")
  rrule.value = original?.rrule || ""
  rrule.placeholder = tr("DTSTART 和 RRULE 各占一行")
  function draw() {
    params.replaceChildren()
    switch (select.value) {
      case "after":
      case "every":
        params.append(label(tr("秒数"), seconds))
        break
      case "at":
        params.append(label(tr("日期"), date), label(tr("时间"), time), label(tr("时区"), zone))
        break
      case "weekly":
        params.append(label(tr("周一至周日用 1–7 表示"), days), label(tr("时间"), time), label(tr("时区"), zone))
        break
      case "daily":
        params.append(label(tr("时间"), time), label(tr("时区"), zone))
        break
      case "cron":
        params.append(label(tr("Cron 表达式"), cron), label(tr("时区"), zone))
        break
      case "rrule":
        params.append(label(tr("RRULE 规则"), rrule))
    }
    for (const node of params.querySelectorAll("input, textarea")) node.setAttribute("required", "")
  }
  select.onchange = draw
  draw()
  function read() {
    const kind = select.value
    const when = { time: time.value.length === 5 ? time.value + ":00" : time.value, time_zone: zone.value.trim() }
    switch (kind) {
      case "after":
      case "every":
        return { kind, [kind + "_seconds"]: seconds.valueAsNumber }
      case "daily":
        return { kind, daily: when }
      case "weekly":
        return { kind, weekly: { ...when, weekdays: days.value.split(/[,，]/).map(Number) } }
      case "at":
        return { kind, at: { ...when, date: date.value } }
      case "cron":
        return { kind, cron: { expression: cron.value.trim(), time_zone: when.time_zone } }
      case "rrule":
        return { kind, rrule: rrule.value.trim() }
    }
  }
  return { selector: label(tr("执行时间"), select), params, read }
}

export function editSchedule(
  original: Schedule | undefined,
  save: (request: Record<string, unknown>) => Promise<void>,
) {
  const dialog = modal(original ? tr("编辑计划") : tr("新建计划"))
  const form = el("form", "task-controls")
  const title = field(tr("名称"), "text", original?.title)
  const prompt = el("textarea")
  prompt.value = original?.prompt ?? ""
  title.required = prompt.required = true
  const timing = timingPicker(original)
  const target = el("select")
  const error = el("p", "problem")
  if (original) target.add(new Option(tr("保留原投递目标"), ""))
  target.add(new Option(tr("首次新建会话并重复使用"), "new_once"))
  target.add(new Option(tr("每次使用新会话"), "new"))
  if (!original || original.target) {
    api
      .sessions()
      .then(sessions => {
        for (const s of sessions) {
          if (s.origin !== "subagent") target.add(new Option(s.title || s.sessionId, "session/" + s.sessionId))
        }
      })
      .catch(e => {
        error.textContent = errorText(e)
      })
  }
  const submit = action(
    original ? tr("保存") : tr("创建计划"),
    async () => {
      if (!form.reportValidity()) return
      const request: Record<string, unknown> = { title: title.value.trim(), prompt: prompt.value.trim() }
      const rule = timing.read()
      if (rule) request.timing = rule
      if (target.value)
        request.target = target.value.startsWith("session/")
          ? { kind: "session", sessionId: target.value.slice(8) }
          : { kind: target.value }
      try {
        await save(request)
        dialog.close()
      } catch (e) {
        error.textContent = errorText(e)
      }
    },
    "primary",
  )
  form.onsubmit = e => {
    e.preventDefault()
    submit.click()
  }
  form.append(label(tr("名称"), title), label(tr("发送给 Agent 的指令"), prompt), timing.selector, timing.params)
  if (!original || original.target) form.append(label(tr("投递目标"), target))
  form.append(error, row(submit))
  dialog.append(form)
  dialog.showModal()
  title.focus()
}
