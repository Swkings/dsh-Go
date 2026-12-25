import { tr } from "../i18n"
import { Hexagon, ListPlus, Plus, Send, Square, Trash2, UserPlus } from "lucide"
import { RoomLog, type Seat } from "../../../runtime/agent-host/lib/hive/room.js"
import { localAgent, type AgentTarget } from "./agentTarget"
import { requestID } from "../requestID"
import { confirmAction } from "./common"
import { button, el, errorText, modal } from "../ui"
import type { Tool, ToolContext } from "../shell"
import "./hive.css"

type Agent = { id: string; label: string }
type Ask = { id: string; title: string; text?: string; free: boolean; options: Agent[] }
type Session = { key: string; label: string; busy: boolean; room?: string; asks?: Ask[] }
type Here = { name: string; agents: Agent[]; sessions: Session[] }
type Room = { room: string; title: string; cwd: string }
type Talk = { from: string; to: string; time: number; text: string }
type Row = Record<string, any>

function seatName(seat: Seat) {
  return seat.name ? seat.name + " · " + seat.label : seat.label
}

function recipients(seats: Map<string, Seat>, label: string) {
  const list = el("select")
  list.setAttribute("aria-label", label)
  list.add(new Option(label, ""))
  for (const seat of seats.values()) list.add(new Option(seatName(seat), seat.id))
  return list
}

function field(label: string, multiline = false) {
  const input = multiline ? el("textarea") : el("input")
  input.placeholder = label
  input.setAttribute("aria-label", label)
  return input
}

export const hive: Tool = {
  id: "hive",
  get label() {
    return tr("蜂巢")
  },
  icon: Hexagon,
  mount: (root, ctx) => mountHive(root, ctx, localAgent),
}

export function mountHive(root: HTMLElement, ctx: ToolContext, target: AgentTarget) {
  const { agent, onAgent, peer } = target
  const watch = requestID()
  const rooms = new Map<string, Room>()
  let here: Here = { name: "", sessions: [], agents: [] }
  let talks: Talk[] = []
  let room = ""
  let log = new RoomLog("")
  let ended = false
  const page = el("div", "hive")
  const top = el("div", "tool-row")
  const heading = el("h2", "", peer ? tr("远端蜂巢 · {0}", peer) : tr("蜂巢"))
  const online = el("span", "muted", peer ? tr("正在连接配对电脑…") : tr("正在连接本机主机…"))
  const create = button(tr("发起协作"), Plus, "primary")
  create.disabled = true
  top.append(heading, online, create)

  const layout = el("div", "hive-layout")
  const nav = el("nav", "hive-nav")
  const main = el("div", "hive-main tool-list")
  const activity = el("section", "tool-list")
  const board = el("section", "tool-list")
  const composer = el("form", "tool-card tool-row")
  const input = field(tr("给群成员发消息"), true)
  const send = button(tr("发送"), Send, "primary")
  let to = recipients(log.seats(), tr("全体成员"))
  send.type = "submit"
  composer.append(input, to, send)
  main.append(board, activity, composer)
  composer.hidden = true
  layout.append(nav, main)
  page.append(top, layout)
  root.append(page)

  async function run(control: HTMLButtonElement, op: string, args: Row, done?: (result: Row) => void) {
    control.disabled = true
    try {
      const result = await agent(op, args)
      if (!ended) done?.(result)
    } catch (error) {
      ctx.notify(errorText(error))
    } finally {
      control.disabled = false
    }
  }

  function select(id: string) {
    if (id === room) return
    room = id
    log = new RoomLog("")
    input.value = ""
    to.value = ""
    render()
    void agent("hive-room", { watch, room }).catch(error => ctx.notify(errorText(error)))
  }

  function membership(id = "") {
    const dialog = modal(id ? tr("添加群成员") : tr("发起协作"))
    const form = el("form", "tool-list hive-form")
    const title = field(tr("协作名称（可选）"))
    const text = field(tr("希望成员一起解决什么问题？"), true)
    const cwd = field(tr("工作目录（默认用户主目录）"))
    text.required = true
    if (!id) form.append(title, text, cwd)
    form.append(el("strong", "", tr("选择参与的 Agent")))
    for (const row of here.agents) {
      const label = el("label", "tool-row")
      const check = el("input")
      check.type = "checkbox"
      check.name = "agent"
      check.value = row.id
      label.append(check, row.label)
      form.append(label)
    }
    const submit = button(id ? tr("添加") : tr("创建并发送"), undefined, "primary")
    submit.type = "submit"
    form.append(submit)
    form.onsubmit = e => {
      e.preventDefault()
      const members = new FormData(form).getAll("agent").map(agent => ({ agent }))
      if (!members.length) return ctx.notify(tr("请至少选择一位成员"))
      const args = id ? { room: id, members } : { members, title: title.value, text: text.value, cwd: cwd.value }
      void run(submit, id ? "room-seat-add" : "room-open", args, result => {
        dialog.close()
        if (!id) select(result.room)
      })
    }
    dialog.append(form)
    dialog.showModal()
  }
  create.onclick = () => membership()
  composer.onsubmit = e => {
    e.preventDefault()
    const text = input.value.trim(),
      id = room
    if (send.disabled || !text) return
    void run(send, "room-say", { room, text, to: to.value || undefined }, () => {
      if (id === room && input.value.trim() === text) input.value = ""
    })
  }

  function showTask(id: string, task?: string, question?: string) {
    const dialog = modal(task ? tr("回答问题") : tr("添加任务"))
    const form = el("form", "tool-list hive-form")
    const text = field(task ? tr("你的回答") : tr("任务内容"), !!task)
    text.required = true
    const assign = recipients(log.seats(), tr("由成员认领"))
    const save = button(task ? tr("回答") : tr("添加"), undefined, "primary")
    save.type = "submit"
    if (question) form.append(el("p", "", question))
    form.append(text)
    if (!task) form.append(assign)
    form.append(save)
    form.onsubmit = event => {
      event.preventDefault()
      const args = task
        ? { room: id, task, text: text.value }
        : { room: id, title: text.value, to: assign.value || undefined }
      void run(save, task ? "room-answer" : "room-add", args, () => dialog.close())
    }
    dialog.append(form)
    dialog.showModal()
  }

  function asks(session: Session) {
    for (const item of session.asks ?? []) {
      const card = el("div", "tool-card tool-list")
      card.append(el("strong", "", session.label + " · " + item.title))
      if (item.text) card.append(el("p", "", item.text))
      const actions = el("div", "tool-row")
      const ask = { key: session.key, ask: item.id }
      for (const option of item.options) {
        const choose = button(option.label)
        choose.onclick = () => void run(choose, "ask-answer", { ...ask, option: option.id })
        actions.append(choose)
      }
      if (item.free) {
        const reply = button(tr("输入回答"))
        reply.onclick = () => {
          const dialog = modal(item.title)
          const text = field(tr("你的回答"), true)
          const save = button(tr("提交"), undefined, "primary")
          save.onclick = () => {
            if (text.value.trim()) void run(save, "ask-answer", { ...ask, text: text.value }, () => dialog.close())
          }
          dialog.append(text, save)
          dialog.showModal()
        }
        actions.append(reply)
      }
      card.append(actions)
      board.append(card)
    }
  }

  function render() {
    const sessions = here.sessions
    online.textContent = here.name
      ? tr("{0} · {1} 个会话运行中", here.name, sessions.filter(s => s.busy).length)
      : peer || tr("本机主机")
    create.disabled = !here.agents.length
    nav.replaceChildren()
    const tab = (title: string, id: string) => {
      const b = button(title, undefined, room === id ? "active" : "")
      b.onclick = () => select(id)
      nav.append(b)
    }
    tab(tr("成员动态"), "")
    for (const row of rooms.values()) tab(row.title || row.room, row.room)
    board.replaceChildren()
    activity.replaceChildren()
    composer.hidden = !room
    if (!room) {
      const lineup = el("div", "tool-card tool-list")
      lineup.append(el("strong", "", tr("可用成员")))
      if (here.agents.length) lineup.append(el("span", "", here.agents.map(a => a.label).join(" · ")))
      else {
        const more = button(peer ? tr("检测远端 Agent") : tr("检测或安装 Agent"))
        more.onclick = () => ctx.open(peer ? "paired-agents" : "agents")
        lineup.append(more)
      }
      for (const s of sessions) {
        lineup.append(el("span", "muted", s.label + (s.busy ? tr(" · 运行中") : tr(" · 空闲"))))
        asks(s)
      }
      board.append(lineup)
      for (const msg of talks.slice().reverse()) {
        const card = el("article", "tool-card")
        const name = (key: string) => sessions.find(s => s.key === key)?.label ?? key.split("/")[0]
        card.append(el("strong", "", name(msg.from) + " → " + name(msg.to)), el("p", "", msg.text))
        activity.append(card)
      }
      return
    }
    const id = room
    const meta = rooms.get(id)
    const header = el("div", "tool-card tool-list")
    const controls = el("div", "tool-row")
    const add = button(tr("添加任务"), ListPlus)
    add.onclick = () => showTask(id)
    const invite = button(tr("添加成员"), UserPlus)
    invite.disabled = !here.agents.length
    invite.onclick = () => membership(id)
    const stop = button(tr("暂停"), Square)
    stop.disabled = log.paused
    stop.onclick = () => void run(stop, "room-stop", { room: id })
    const remove = button(tr("删除群"), Trash2, "danger")
    remove.onclick = () =>
      confirmAction(tr("删除群"), tr("永久删除该群并停止所有任务？"), () => agent("room-delete", { room: id }))
    controls.append(add, invite, stop, remove)
    const seats = log.seats()
    const who = (key: string) => (key === "you" ? tr("我") : seats.get(key)?.name || seats.get(key)?.label || key)
    header.append(
      el("strong", "", (meta?.title || id) + (log.paused ? tr(" · 已暂停") : "")),
      el("span", "muted", [meta?.cwd, ...Array.from(seats.values(), seatName)].filter(Boolean).join(" · ")),
      controls,
    )
    board.append(header)
    sessions.filter(s => s.room === id).forEach(asks)
    const next = recipients(seats, tr("全体成员"))
    if (seats.has(to.value)) next.value = to.value
    to.replaceWith(next)
    to = next
    const labels = { open: tr("待认领"), doing: tr("进行中"), need: tr("待回答"), done: tr("已完成") }
    for (const task of log.board().values()) {
      const row = el("div", "tool-card")
      const title = el("div", "tool-row")
      title.append(
        el("strong", "", task.title),
        el("small", "muted", labels[task.state] + (task.who ? " · " + who(task.who) : "")),
      )
      if (task.state === "need") {
        const answer = button(tr("回答"))
        answer.onclick = () => showTask(id, task.id, task.question)
        title.append(answer)
      } else if (task.state === "open") {
        const list = recipients(seats, tr("分配给…"))
        list.onchange = () => {
          if (list.value)
            void agent("room-assign", { room: id, task: task.id, to: list.value }).catch(error => {
              list.value = ""
              ctx.notify(errorText(error))
            })
        }
        title.append(list)
      }
      row.append(title)
      if (task.result) row.append(el("p", "", task.result))
      if (task.state === "need" && task.question) row.append(el("p", "", task.question))
      for (const other of task.others) row.append(el("p", "", who(other.who) + " · " + other.result))
      board.append(row)
    }
    for (const line of log.all()) {
      if (!line.say && !line.trouble) continue
      const card = el("article", "tool-card")
      const target = line.to?.length ? " → " + line.to.map(who).join("、") : ""
      card.append(
        el("strong", "", who(line.by) + target),
        el("p", line.trouble ? "danger" : "", line.say || line.trouble),
      )
      activity.append(card)
    }
  }

  const off = onAgent(data => {
    if (data.op === "disconnected") {
      online.textContent = tr("主机已断开，请重新打开蜂巢")
      return
    }
    if (data.op !== "hive" || data.watch !== watch) return
    if (data.gone) {
      if (data.name === "hive") online.textContent = tr("主机不支持蜂巢")
      else if (data.name === "t/" + room) select("")
      return
    }
    if (data.name === "hive") {
      if (data.reset) rooms.clear()
      for (const row of data.entries) {
        if (row.here) here = row.here
        if (row.room && !row.deleted) rooms.set(row.room, row)
        if (row.deleted) {
          rooms.delete(row.room)
          if (room === row.room) select("")
        }
      }
    } else if (data.name === "talk") {
      talks = (data.reset ? data.entries : talks.concat(data.entries)).slice(-500)
    } else if (data.name === "t/" + room) {
      if (data.reset) log = new RoomLog("")
      for (const entry of data.entries) log.know(entry)
      if (log.deleted) select("")
    }
    render()
  })
  const start = agent("hive-watch", { watch })
  start.catch(error => {
    online.textContent = errorText(error)
  })
  return () => {
    ended = true
    off()
    void start.then(() => agent("hive-stop", { watch })).catch(() => {})
  }
}
