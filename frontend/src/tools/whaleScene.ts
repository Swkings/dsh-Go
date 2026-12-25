import { tr } from "../i18n"
import { button, el, modal } from "../ui"
import type { Island } from "./porchView"
import { frameSource, sceneData } from "./whaleSceneFrame"
import "./whaleScene.css"

export function whaleScene(island?: Island) {
  const label = island ? tr("第 {0} 号鲸屿", String(island.serialNo).padStart(5, "0")) : tr("鲸屿 · 3D 盒庭")
  const dialog = modal(label)
  dialog.className = "whale-scene"
  const stage = el("div", "whale-stage")
  const status = el("p", "", tr("正在点亮 3D 鲸屿暖灯…"))
  status.setAttribute("role", "status")
  const controls = el("div", "whale-controls")
  controls.hidden = true
  const moods = { morning: tr("清晨"), sunset: tr("落日"), night: tr("深夜") }
  const cameras = { overview: tr("全览"), whale: tr("小鲸鱼"), plaque: tr("铭牌") }
  const frame = el("iframe")
  frame.title = label
  frame.referrerPolicy = "no-referrer"
  frame.setAttribute("sandbox", "allow-scripts")
  frame.tabIndex = -1
  const channel = new MessageChannel()
  const port = channel.port1
  let ended = false

  function options(items: Record<string, string>) {
    const bar = el("div", "tool-row")
    const buttons = Object.entries(items).map(([value, label]) => {
      const b = button(label)
      b.onclick = () => {
        if (dialog.open && !ended && !controls.hidden) port.postMessage(value)
      }
      bar.append(b)
      return b
    })
    controls.append(bar)
    return (value: string) => {
      if (!Object.hasOwn(items, value)) return
      buttons.forEach(b => b.setAttribute("aria-pressed", String(b.textContent === items[value])))
    }
  }
  const mood = options(moods)
  const camera = options(cameras)
  function stop() {
    if (ended) return
    ended = true
    clearTimeout(timer)
    port.close()
    frame.remove()
  }
  function fail() {
    if (ended) return
    stop()
    controls.hidden = true
    status.hidden = false
    status.textContent = tr("3D 鲸屿引擎暂时无法加载，可稍后重试。")
  }
  const timer = window.setTimeout(fail, 25000)
  port.onmessage = ({ data }) => {
    if (ended || !dialog.open || typeof data !== "string") return
    if (data === "failed") return fail()
    if (data === "ready") {
      clearTimeout(timer)
      status.hidden = true
      frame.classList.add("ready")
      frame.tabIndex = 0
      controls.hidden = false
    } else {
      camera(data)
      mood(data)
    }
  }
  frame.onerror = fail
  frame.onload = () => {
    if (ended || !dialog.open) return
    frame.onload = null
    // A sandboxed srcdoc has no target origin. Send the port to that
    // exact window, then exchange data only over its private channel.
    frame.contentWindow!.postMessage("dsh:whale", "*", [channel.port2])
    port.postMessage({ type: "configure", ...sceneData(island) })
  }
  stage.append(status)
  dialog.append(stage, controls)
  dialog.addEventListener("close", stop, { once: true })
  dialog.showModal()
  void import("../../../app/assets/whale_island/index.html?raw")
    .then(asset => {
      if (ended || !dialog.open) return
      frame.srcdoc = frameSource(asset.default)
      stage.append(frame)
    })
    .catch(fail)
  return () => {
    stop()
    dialog.close()
  }
}
