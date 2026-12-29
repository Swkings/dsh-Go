import { System } from "@wailsio/runtime"
import { ClipboardPaste, FileClock, FolderOpen, History, Pause, Play } from "lucide"
import type { Entry, Replay } from "../../bindings/github.com/Swkings/dsh-Go/internal/share/models"
import { api } from "../api"
import { hostedError, hostedHistory } from "../hosted"
import { tr } from "../i18n"
import { maskSecrets, withoutAppNotes } from "../privacy"
import { assistantMarkdown, disposeCards } from "../dshUI"
import { markReply, replyMessage, showReplies } from "../dshUIReplyHistory"
import { elapsed, replayError } from "../replayReview"
import type { Tool } from "../shell"
import { button, el, icon, iconButton, setIconTitle } from "../ui"
import "../replay.css"

function entryRow(e: Entry, replay: Replay) {
  const labels: Record<string, string> = {
    user: tr("我"),
    reply: "DSH",
    tool: tr("工具"),
    turn: tr("回合"),
    notice: tr("系统"),
    todos: tr("任务列表"),
    command: tr("命令"),
    goal: tr("会话目标"),
  }
  const row = el("article", "replay-row " + e.type)
  const head = el("header")
  const info = [
    e.model,
    e.status,
    e.end,
    e.phase,
    e.kind,
    e.ok === false ? tr("失败") : "",
    e.cut ? tr("已中断") : "",
  ]
    .filter(Boolean)
    .join(" · ")
  head.append(
    el("strong", "", labels[e.type]),
    el("small", "muted", maskSecrets(info)),
    el("time", "muted", elapsed(e.t)),
  )
  row.append(head)
  const line = (text?: string) => {
    if (text) row.append(el("div", "plain", maskSecrets(text)))
  }
  if (e.think) {
    const details = el("details")
    details.append(el("summary", "", tr("思考过程")), el("div", "plain", maskSecrets(e.think)))
    row.append(details)
  }
  if (e.type === "reply") {
    const text = maskSecrets(e.text || e.plain || "")
    if (text) {
      const body = e.text ? assistantMarkdown(text) : el("div", "plain", text)
      replyMessage(row, body, text)
      row.append(body)
    }
  } else {
    line(e.name)
    line(e.line)
    line(e.summary)
    if (e.type === "user" && e.text) {
      const text = maskSecrets(withoutAppNotes(e.text))
      const bubble = el("div", "plain", text)
      markReply(row, bubble, text)
      row.append(bubble)
    } else line(e.text)
    if (e.args) row.append(el("pre", "", maskSecrets(e.args)))
    line(e.result)
    line(e.error)
  }
  for (const item of e.items ?? []) line(item.status + " · " + item.text)
  for (const file of e.files ?? []) line(file.name)
  for (const photo of e.images ?? []) {
    const asset = replay.assets?.[photo.id]
    const label = maskSecrets(photo.name || tr("[图片]"))
    if (!asset || !/^image\/(png|jpeg|webp|gif)$/.test(asset.type)) {
      line(label)
      continue
    }
    const image = el("img")
    image.alt = label
    image.loading = "lazy"
    image.src = "data:" + asset.type + ";base64," + asset.data
    row.append(image)
  }
  return row
}

export function mountReplay(parent: HTMLElement, replay: Replay) {
  const entries = replay.entries ?? []
  const controls = el("div", "tool-row replay-controls")
  const body = el("section", "replay-body")
  const progress = el("input")
  progress.type = "range"
  progress.min = "1"
  progress.max = String(entries.length)
  progress.setAttribute("aria-label", tr("回放位置"))
  const count = el("output")
  const play = iconButton(tr("播放"), Play)
  const speed = el("select")
  speed.setAttribute("aria-label", tr("播放速度"))
  for (const value of [1, 2, 4, 8]) speed.add(new Option(value + "×", String(value)))
  const earlier = button(tr("加载更早消息"))
  const title = el("h2", "", maskSecrets(replay.title))
  const metadata = el(
    "p",
    "muted",
    maskSecrets([replay.start, replay.model, replay.app].filter(Boolean).join(" · ")),
  )
  controls.append(play, progress, count, speed)
  parent.replaceChildren(title, metadata, controls, body)
  if (!entries.length) {
    controls.hidden = true
    body.append(el("p", "muted", tr("没有可回放的消息。")))
    return () => {}
  }
  let position = 0
  let first = 0
  let timer: number | undefined
  function stop() {
    clearTimeout(timer)
    timer = undefined
    setIconTitle(play, tr("播放"))
    play.replaceChildren(icon(Play))
  }
  function show(to: number) {
    const from = Math.max(0, to - 80)
    if (to !== position + 1 || position === 0) {
      body.replaceChildren(earlier)
      first = from
      position = first
    } else if (first < from) {
      body.children[1].remove()
      first++
    }
    while (position < to) body.append(entryRow(entries[position++], replay))
    showReplies(body)
    earlier.hidden = first === 0
    count.textContent = position + " / " + entries.length
    progress.value = String(position)
    body.scrollTop = body.scrollHeight
  }
  earlier.onclick = () => {
    stop()
    const top = body.scrollHeight
    const before = Math.max(0, first - 80)
    earlier.after(...entries.slice(before, first).map(e => entryRow(e, replay)))
    showReplies(body)
    first = before
    earlier.hidden = !first
    body.scrollTop += body.scrollHeight - top
  }
  function advance() {
    clearTimeout(timer)
    if (position === entries.length) return stop()
    const delay = (entries[position].t - entries[position - 1].t) / Number(speed.value)
    timer = window.setTimeout(() => {
      show(position + 1)
      advance()
    }, delay)
  }
  play.onclick = () => {
    if (timer !== undefined) return stop()
    if (position === entries.length) show(1)
    setIconTitle(play, tr("暂停"))
    play.replaceChildren(icon(Pause))
    advance()
  }
  speed.onchange = () => {
    if (timer !== undefined) advance()
  }
  progress.oninput = () => {
    stop()
    show(progress.valueAsNumber)
  }
  play.disabled = progress.disabled = speed.disabled = entries.length === 1
  show(entries.length)
  return () => {
    stop()
    disposeCards(body)
  }
}

export const replay: Tool = {
  id: "replay",
  get label() {
    return tr("对话回放")
  },
  icon: FileClock,
  get group() {
    return tr("个性化")
  },
  mount(root) {
    const open = button(tr("打开回放文件"), FolderOpen, "primary")
    const clipboard = button(tr("从剪贴板打开分享链接"), ClipboardPaste)
    const history = button(tr("我的分享链接"), History)
    const actions = el("div", "tool-row replay-open")
    actions.append(open)
    if (import.meta.env.MODE !== "ohos") actions.append(clipboard, history)
    const picker = el("input")
    picker.type = "file"
    picker.accept = ".dshgo"
    picker.hidden = true
    const status = el("p", "problem")
    status.setAttribute("role", "alert")
    const viewer = el("div", "tool-card")
    viewer.hidden = true
    const intro = el("p", "muted", tr("在本机打开 .dshgo 文件。内容不会上传或发送到对话。"))
    if (import.meta.env.MODE !== "ohos")
      intro.append(" ", tr("打开分享链接时仅向 go.chimneys.ai 请求密文，解密在本机完成。"))
    root.append(actions, picker, intro, status, viewer)
    let stop: (() => void) | undefined
    let disposed = false
    async function load(file?: File, hostedID?: string) {
      if (disposed || open.disabled) return
      open.disabled = clipboard.disabled = history.disabled = true
      status.textContent = hostedID === undefined ? "" : tr("正在读取分享内容…")
      status.className = "muted"
      try {
        if (file && file.size > 4 * 1024 * 1024) throw new Error("share/too-large")
        const value =
          hostedID !== undefined
            ? await api.openHosted(hostedID)
            : file
              ? await api.decodeReplay(await file.text())
              : await api.openReplay()
        status.textContent = ""
        if (disposed || !value) return
        stop?.()
        viewer.hidden = false
        stop = mountReplay(viewer, value)
      } catch (error) {
        status.className = "problem"
        if (!disposed) status.textContent = hostedID !== undefined ? hostedError(error) : replayError(error)
      } finally {
        open.disabled = clipboard.disabled = history.disabled = false
      }
    }
    picker.onchange = () => {
      const file = picker.files?.[0]
      if (file) void load(file)
      picker.value = ""
    }
    open.onclick = () => (System.IsMobile() ? picker.click() : void load())
    clipboard.onclick = () => void load(undefined, "")
    history.onclick = () => void hostedHistory(id => void load(undefined, id))
    return () => {
      disposed = true
      stop?.()
    }
  },
}
