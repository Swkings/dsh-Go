import { ChevronRight } from "lucide"
import type { ChatEvent, Message } from "./api"
import { tr } from "./i18n"
import { button, el } from "./ui"

type Call = {
  id?: string
  start: HTMLElement
  result?: HTMLElement
  failed?: boolean
  live?: boolean
}

// The Host sends a call and its result as separate rows. Keep both sequence
// anchors and the original details and card actions in place.
class Run {
  readonly calls: Call[] = []
  private settled: Call[] = []
  private toggle?: HTMLButtonElement
  private failed = 0
  private open = false

  constructor(
    private expanded: Set<number>,
    private groups: WeakMap<HTMLElement, Run>,
  ) {}

  get first() {
    return this.calls[0].start
  }

  private reflect(call: Call) {
    const hide = !!this.toggle && !this.open && !call.live
    // The first message owns the group button, so a folded turn can hide
    // both the group button and the first call in a single operation.
    const target = call.start === this.first ? call.start.querySelector(":scope > details") : call.start
    target?.classList.toggle("tool-hidden", hide)
    call.result?.classList.toggle("tool-hidden", hide)
  }

  private show(open: boolean) {
    this.open = open
    this.toggle!.setAttribute("aria-expanded", String(open))
    for (const call of this.calls) {
      const seq = Number(call.start.dataset.seq)
      if (open) this.expanded.add(seq)
      else this.expanded.delete(seq)
      this.reflect(call)
    }
  }

  reveal() {
    if (this.toggle && !this.open) this.show(true)
  }

  private label() {
    if (!this.toggle) return
    const count = tr("{0} 次工具调用", this.calls.length)
    this.toggle.querySelector("span")!.textContent = count
    this.toggle.querySelector("small")!.textContent = this.failed ? tr("失败") + " " + this.failed : ""
  }

  add(call: Call) {
    this.settleBatch()
    this.calls.push(call)
    this.groups.set(call.start, this)
    if (call.result) this.groups.set(call.result, this)
    if (call.failed) this.failed++
    if (this.calls.length < 3) return
    if (!this.toggle) {
      const toggle = (this.toggle = button("", ChevronRight, "tool-group"))
      toggle.append(el("span"), el("small", "problem"))
      toggle.onclick = () => this.show(!this.open)
      this.first.prepend(toggle)
      this.show(
        this.calls.some(
          ({ start }) => this.expanded.has(Number(start.dataset.seq)) || start.matches(":focus-within"),
        ),
      )
    } else {
      const seq = Number(call.start.dataset.seq)
      if (this.expanded.has(seq)) this.reveal()
      if (this.open) this.expanded.add(seq)
      this.reflect(call)
    }
    this.label()
  }

  settle(call: Call, trailing: boolean) {
    if (call.live && trailing) this.settled.push(call)
    else call.live = false
    this.reflect(call)
  }

  finish(call: Call, row: HTMLElement, message: Message, trailing: boolean) {
    call.result = row
    this.groups.set(row, this)
    // An unavailable sandbox can be followed by the actual, approved retry.
    if (message.toolFailed && !message.text.includes("no sandbox backend is usable")) {
      call.failed = true
      this.failed++
      this.label()
    }
    this.settle(call, trailing)
  }

  // A settled batch stays visible until the next call or the assistant
  // resumes. A still-running parallel call never disappears with it.
  private settleBatch() {
    for (const call of this.settled) {
      call.live = false
      this.reflect(call)
    }
    this.settled.length = 0
  }

  restoreLive(pending: Map<string, Call>, trailing: boolean) {
    const active = this.calls.filter(call => call.id && pending.get(call.id) === call)
    if (trailing && !active.length) {
      const last = this.calls.at(-1)!
      active.push(last)
      this.settled.push(last)
    }
    for (const call of active) {
      call.live = true
      this.reflect(call)
    }
  }

  close(remove = false) {
    if (remove) {
      this.toggle?.remove()
      this.toggle = undefined
    }
    for (const call of this.calls) {
      if (!remove && !call.live) continue
      call.live = false
      this.reflect(call)
    }
    this.settled = []
  }
}

export class ToolGroups {
  private expanded = new Set<number>()
  private groups = new WeakMap<HTMLElement, Run>()
  private pending = new Map<string, Call>()
  private tail?: Run
  private running = false

  reset() {
    this.tail = undefined
    this.pending.clear()
    this.expanded.clear()
    this.groups = new WeakMap()
    this.running = false
  }

  anchor(row: HTMLElement) {
    return row.classList.contains("tool-hidden") ? (this.groups.get(row)?.first ?? row) : row
  }

  reveal(row: HTMLElement) {
    this.groups.get(row)?.reveal()
  }

  status(event: ChatEvent) {
    if (event.turns?.length || !event.running || !this.running) this.end(!!event.running)
  }

  // A result with no displayable content produces activity but no row.
  idle() {
    for (const call of this.pending.values()) {
      const group = this.groups.get(call.start)!
      group.settle(call, group === this.tail)
    }
    this.pending.clear()
  }

  end(running = this.running) {
    this.idle()
    this.tail?.close()
    this.tail = undefined
    this.running = running
  }

  rebuild(
    root: HTMLElement,
    records: Message[],
    edges: NonNullable<ChatEvent["turns"]>,
    running = this.running,
    active = this.pending.size > 0,
  ) {
    this.end(false)
    for (const toggle of root.querySelectorAll(".tool-group")) toggle.remove()
    for (const target of root.querySelectorAll(".tool-hidden")) target.classList.remove("tool-hidden")
    this.groups = new WeakMap()
    const rows = new Map<number, HTMLElement>()
    for (const row of root.querySelectorAll<HTMLElement>(":scope > .message.tool"))
      rows.set(Number(row.dataset.seq), row)
    let edge = 0
    for (const message of records) {
      while (edge < edges.length && edges[edge].seq < message.seq) {
        this.end()
        edge++
      }
      this.append(message, rows.get(message.seq))
    }
    if (edge < edges.length) this.end()
    this.running = running
    if (!active) this.pending.clear()
    if (running) {
      const live = new Set([...this.pending.values()].map(call => this.groups.get(call.start)!))
      if (this.tail) live.add(this.tail)
      for (const group of live) group.restoreLive(this.pending, group === this.tail)
    }
  }

  append(message: Message, row?: HTMLElement) {
    if (message.role !== "tool" || !row) return this.end()
    const id = message.toolCallId
    const card = message.toolView || message.attachments?.length
    if (message.toolStart) {
      if (card || message.text === "peers_send" || message.text === "peers_wait") return this.end()
      const call = { id, start: row, live: this.running && !!id }
      if (id) this.pending.set(id, call)
      this.tail ??= new Run(this.expanded, this.groups)
      this.tail.add(call)
      return
    }
    const call = id && this.pending.get(id)
    if (!call) return this.end()
    this.pending.delete(id)
    const run = this.groups.get(call.start)!
    if (!card) {
      run.finish(call, row, message, this.tail === run)
      return
    }
    // A card may arrive after later calls have started. Split where it was
    // requested, retaining each other call's link to its eventual result.
    const index = run.calls.indexOf(call)
    this.groups.delete(call.start)
    run.close(true)
    const before = new Run(this.expanded, this.groups)
    for (const item of run.calls.slice(0, index)) before.add(item)
    const after = new Run(this.expanded, this.groups)
    for (const item of run.calls.slice(index + 1)) after.add(item)
    if (this.tail === run) this.tail = after.calls.length ? after : undefined
    if (this.running) {
      before.restoreLive(this.pending, false)
      after.restoreLive(this.pending, after === this.tail)
    }
  }
}
