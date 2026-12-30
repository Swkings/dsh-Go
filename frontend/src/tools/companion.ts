import { Heart } from "lucide"
import { Companion, ExportCompanion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { api } from "../api"
import { translatedLabels, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { el, modal, notify } from "../ui"
import { action, card, confirmAction, field, row } from "./common"
import { live2d } from "./live2d"
import { companionSignals } from "./companionSignals"
import { companionRooms } from "./companionRooms"
import { companionTasks } from "./companionTasks"
import { companionLight } from "./companionLight"
import {
  changes,
  editMemory,
  failure,
  formatTime,
  memoryCard,
  store,
  type Version,
  type Memory,
  type Book,
} from "./companionMemory"
import "./companion.css"

interface Snapshot extends Version {
  asOf: number
  widgetError?: string
  state: {
    valence: number
    energy: number
    closeness: number
    activity: string
    activityUntil: number | null
    lastVisitAt: number | null
    lastInteractionAt: number | null
    thought?: string
  }
  capabilities: { memories: boolean; context: boolean; export: boolean }
}

const moods = translatedLabels({ idle: "休息中", snack: "吃点心", play: "玩耍中", rest: "睡眠中" })
const thoughts = translatedLabels({
  "enjoy-company": "有你陪着真好。",
  "enjoy-snack": "点心真好吃。",
  "enjoy-play": "一起玩真开心。",
  rest: "我先歇一会儿。",
  "take-it-easy": "今天慢慢来吧。",
})

function statusPanel(panel: HTMLElement, { state }: Snapshot, interact: (type: string) => Promise<void>) {
  const title = el("h3")
  const thought = el("p")
  const levels = row()
  for (const [label, value] of [
    [tr("心情"), state.valence],
    [tr("精力"), state.energy],
    [tr("亲密度"), state.closeness],
  ] as const) {
    const line = el("label", "muted", label + " " + Math.round(value * 100) + "% ")
    const gauge = el("meter")
    gauge.value = value
    line.append(gauge)
    levels.append(line)
  }
  const events = row()
  for (const [type, label] of Object.entries({
    visit: tr("探望"),
    pet: tr("摸摸"),
    snack: tr("点心"),
    play: tr("玩耍"),
    rest: tr("休息"),
  })) {
    events.append(action(label, () => interact(type)))
  }
  const clock = el("div", "companion-clock muted")
  const current = el("small")
  clock.append(current)
  if (state.lastVisitAt != null) clock.append(el("small", "", tr("上次探望 {0}", formatTime(state.lastVisitAt))))
  if (state.lastInteractionAt != null)
    clock.append(el("small", "", tr("上次互动 {0}", formatTime(state.lastInteractionAt))))
  panel.replaceChildren(title, thought, levels, events, clock)
  return (at: number) => {
    current.textContent = tr("主机时间 {0}", formatTime(at))
    const left = Math.ceil(((state.activityUntil ?? 0) - at) / 1000)
    const ended = state.activity !== "idle" && left <= 0
    const activity = ended ? "idle" : state.activity
    const countdown =
      activity === "idle" ? "" : " · " + Math.floor(left / 60) + ":" + String(left % 60).padStart(2, "0")
    title.textContent = (moods[activity] || moods.idle) + countdown
    thought.textContent = ended ? "" : (thoughts[state.thought ?? ""] ?? "")
    thought.hidden = !thought.textContent
  }
}

export const companion: Tool = {
  id: "companion",
  get label() {
    return tr("伙伴小屋")
  },
  icon: Heart,
  get group() {
    return tr("生活")
  },
  mount(root, ctx) {
    if (!ctx.connected) {
      const local = el("div", "tool-list")
      const stage = import.meta.env.MODE === "ohos" ? undefined : live2d("")
      root.append(
        row(
          el("h2", "", tr("轻量对话")),
          action(tr("连接主机"), () => ctx.open("chat")),
        ),
      )
      if (stage) root.append(stage.element)
      root.append(local)
      const dispose = companionLight(local)
      return () => {
        dispose()
        stage?.dispose()
      }
    }
    const state = card(tr("正在读取伙伴状态…"))
    const memories = el("div", "tool-list")
    const problem = el("p", "problem")
    problem.setAttribute("role", "alert")
    const refresh = action(tr("刷新"), () => load(true))
    let closeLocal: (() => void) | undefined
    const light = action(tr("轻量对话"), () => {
      const dialog = modal(tr("轻量对话"))
      const local = el("div", "tool-list")
      dialog.append(local)
      dialog.showModal()
      const dispose = companionLight(local)
      closeLocal = () => {
        dispose()
        dialog.close()
      }
      dialog.addEventListener(
        "close",
        () => {
          closeLocal = undefined
        },
        { once: true },
      )
    })
    let interact: ((type: string) => Promise<void>) | undefined
    const stage = import.meta.env.MODE === "ohos" ? undefined : live2d("", async type => interact?.(type))
    const signals = companionSignals()
    const toolbar = row(el("h2", "", tr("伙伴小屋")), light, refresh)
    root.append(toolbar, problem, state)
    if (stage) root.append(stage.element)
    root.append(signals.element, memories)
    let active = true
    let generation = 0
    let cleanup = () => {}

    async function load(refreshSignals = false) {
      if (!active) return
      const owner = ++generation
      cleanup()
      const current = () => active && owner === generation
      let popup: HTMLDialogElement | undefined
      let taskOwner: string | undefined
      // The task store remains usable if the separate memory snapshot fails.
      const tasks = action(tr("伙伴任务"), async () => {
        if (!current()) return
        const connection = taskOwner ?? (await api.promptConnection())
        if (current()) popup = companionTasks(connection)
      })
      toolbar.insertBefore(tasks, refresh)
      let timer: number | undefined
      let pending: ReturnType<typeof Companion> | undefined
      const cancel = () => {
        const request = pending
        pending = undefined
        void request?.cancel()
      }
      cleanup = () => {
        interact = undefined
        tasks.remove()
        cancel()
        clearInterval(timer)
        popup?.close()
      }
      let busy = false
      problem.textContent = ""
      state.hidden = false
      state.replaceChildren(el("h3", "", tr("正在读取伙伴状态…")))
      memories.replaceChildren()

      function confirm(title: string, detail: string, work: () => Promise<void>) {
        if (!current() || busy) return
        const dialog = confirmAction(title, detail, async () => {
          if (!current() || !dialog.open || busy) return
          busy = true
          try {
            await work()
          } catch (e) {
            if (current() && dialog.open) throw new Error(failure(e, true))
          } finally {
            busy = false
          }
        })
        popup = dialog
      }

      try {
        const snapshot: Snapshot = await (pending = Companion("state", null))
        pending = undefined
        if (!current()) return
        const { capabilities, connection, storeId, revision } = snapshot
        taskOwner = connection
        void signals.bind({ connection, storeId }, refreshSignals)
        // The phone and host clocks can be hours apart. Only elapsed time
        // since this projection is measured on this device.
        const started = performance.now()
        const now = () => snapshot.asOf + (performance.now() - started)
        interact = async type => {
          if (!current() || busy) return
          busy = true
          state.inert = true
          try {
            const result = await Companion("interact", { ...changes(snapshot), type })
            if (!current()) return
            if (result.eventApplied === false) notify(tr("同一互动需间隔 30 秒，本次未生效。"))
            await load()
          } catch (e) {
            if (current()) problem.textContent = failure(e, true)
          } finally {
            state.inert = false
            busy = false
          }
        }
        const tick = statusPanel(state, snapshot, interact)
        state.append(
          action(tr("伙伴对话"), () => {
            popup = companionRooms(snapshot, ctx.openSession)
          }),
        )
        if (snapshot.widgetError === "companion/widget-failed") {
          const warning = el("small", "muted", tr("桌面卡片未能更新。"))
          warning.setAttribute("role", "status")
          state.append(warning)
        }
        stage?.update(snapshot.state, now)
        let expire = () => {}
        tick(now())
        timer = window.setInterval(() => {
          tick(now())
          expire()
        }, 1000)
        if (!capabilities?.memories && !capabilities?.export && !capabilities?.context) return
        const toolbar = row(el("h3", "", tr("记忆")))
        memories.append(toolbar)
        if (capabilities.export) {
          toolbar.append(
            action(tr("导出 JSON"), () =>
              confirm(
                tr("导出未加密的伙伴数据？"),
                tr(
                  "JSON 文件将包含当前主机的伙伴状态、全部记忆及来源信息，包括已过期的记忆。文件为明文，请妥善保管。",
                ),
                async () => {
                  const saved = await ExportCompanion(connection, storeId, revision)
                  if (current() && saved) notify(tr("伙伴数据已导出。"))
                },
              ),
            ),
          )
        }
        let all: Memory[] = []
        // Reading the book can observe a later revision than the state panel.
        // Only edits to displayed records use this newer version.
        const bookVersion = { connection, storeId, revision }
        if (capabilities.memories) {
          const book: Book = await (pending = Companion("memories", store(snapshot)))
          pending = undefined
          if (!current()) return
          if (book.storeId !== storeId) throw new Error("companion/store-changed")
          bookVersion.revision = book.revision
          all = book.memories.sort((a, b) => Number(b.pinned) - Number(a.pinned) || b.updatedAt - a.updatedAt)
          toolbar.append(action(tr("添加记忆"), () => edit(), "primary"))
          if (all.length)
            toolbar.append(
              action(
                tr("清空记忆"),
                () =>
                  confirm(
                    tr("清空主机上的所有记忆？"),
                    tr(
                      "将永久删除当前主机的全部 {0} 条伙伴记忆，包括置顶和已过期的记忆。此操作无法撤销，不会清除聊天记录。",
                      all.length,
                    ),
                    async () => {
                      await Companion("clear", changes(bookVersion))
                      if (current()) await load()
                    },
                  ),
                "danger",
              ),
            )
        }
        function edit(memory?: Memory) {
          if (!current() || busy) return
          popup = modal(memory ? tr("编辑记忆") : tr("添加记忆"))
          editMemory(popup, bookVersion, load, now, memory)
        }
        const notice = el("p", "muted companion-status")
        notice.setAttribute("role", "status")
        const list = el("div", "tool-list")
        let showingAll = false
        function show(rows: Memory[], filtered = false, nextExpiry?: number | null) {
          showingAll = !filtered
          const at = now()
          let deadline = nextExpiry ?? Infinity
          list.replaceChildren(
            ...rows.map(memory => {
              const item = memoryCard(memory, at)
              if (memory.expiresAt !== null && (filtered || memory.expiresAt > at))
                deadline = Math.min(deadline, memory.expiresAt)
              if (capabilities.memories)
                item.append(
                  row(
                    action(tr("编辑"), () => edit(memory)),
                    action(
                      tr("删除"),
                      () =>
                        confirm(tr("删除这条记忆？"), maskSecrets(memory.text), async () => {
                          await Companion("forget", { ...changes(bookVersion), id: memory.id })
                          if (current()) await load()
                        }),
                      "danger",
                    ),
                  ),
                )
              return item
            }),
          )
          expire = () => {
            if (now() < deadline) return
            if (!filtered) return show(all)
            expire = () => {}
            list.replaceChildren()
            notice.textContent = tr("有记忆已到期，请重新检索。")
          }
          if (filtered) expire()
        }
        if (capabilities.context) {
          const query = field(tr("检索记忆"), "search")
          const reset = () => {
            cancel()
            notice.textContent = ""
            if (!showingAll) show(all)
          }
          const submit = async () => {
            if (!current() || busy) return
            cancel()
            if ([...query.value].length > 256) {
              notice.textContent = tr("查询最多 256 个字符。")
              return
            }
            notice.textContent = tr("正在加载…")
            const request = (pending = Companion("context", {
              ...store(snapshot),
              query: query.value,
              limit: 12,
            }))
            try {
              const result: Book = await request
              if (!current() || pending !== request) return
              if (result.storeId !== storeId) throw new Error("companion/store-changed")
              if (result.revision !== bookVersion.revision) throw new Error("companion/conflict")
              notice.textContent = result.truncated
                ? tr("仅显示部分结果，请缩小查询范围。")
                : result.memories.length
                  ? ""
                  : tr("未找到相关记忆。")
              show(result.memories, true, result.nextExpiryAt)
            } catch (e) {
              if (current() && pending === request) notice.textContent = failure(e)
            } finally {
              if (pending === request) pending = undefined
            }
          }
          query.oninput = reset
          query.onkeydown = event => {
            if (event.key === "Enter" && !event.isComposing && event.keyCode !== 229) {
              event.preventDefault()
              void submit()
            }
          }
          memories.append(
            row(
              query,
              action(tr("搜索"), submit),
              action(tr("清除搜索"), () => {
                query.value = ""
                reset()
              }),
            ),
            el(
              "small",
              "muted",
              tr("查询仅发给当前主机，不会自动加入对话。结果排除过期记忆，可能包含最多两条未匹配的置顶记忆。"),
            ),
          )
        }
        memories.append(notice, list)
        show(all)
      } catch (e) {
        pending = undefined
        if (current()) {
          problem.textContent = failure(e)
          if (timer === undefined) {
            signals.reset()
            state.replaceChildren()
            state.hidden = true
          }
        }
      }
    }
    void load()
    return () => {
      active = false
      closeLocal?.()
      signals.dispose()
      stage?.dispose()
      cleanup()
    }
  },
}
