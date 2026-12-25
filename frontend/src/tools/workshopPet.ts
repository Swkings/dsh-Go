import { tr } from "../i18n"
import { followPet, type PetTimings } from "../petMood"
import { button, el, modal } from "../ui"
import { action, row } from "./common"
import { petOverlay } from "./petOverlay"
import { type Detail, raster, titleOf } from "./workshopModel"

interface Pet {
  canvas: { w: number; h: number }
  pixelArt?: boolean
  timings?: PetTimings
  states: Record<string, string[]>
  bonus?: Record<string, { anims: string[]; chance: number }>
  tiers?: Record<string, { min: number; anim: string }[]>
  reactions?: Record<string, string | string[]>
  animations: Record<
    string,
    {
      sheet: string
      cols: number
      loop?: boolean
      frames: { i: number; ms: number }[]
      box: { x: number; y: number; w: number; h: number }
    }
  >
}

// Animation cells can repeat and have different durations. A single CSS
// steps() cycle would skip holds and get the second row of a sheet wrong.
export function sprite(detail: Detail, lifetime: AbortSignal) {
  const pack = detail.manifest as unknown as Pet
  const stage = el("span", "ws-sprite")
  stage.setAttribute("aria-hidden", "true")
  const { w, h } = pack.canvas
  stage.style.aspectRatio = `${w} / ${h}`
  const cell = el("span")
  const image = el("img")
  image.alt = ""
  image.draggable = false
  image.style.imageRendering = pack.pixelArt === false ? "auto" : "pixelated"
  cell.append(image)
  stage.append(cell)
  const reduced = matchMedia("(prefers-reduced-motion: reduce)")
  let timer = 0
  let home = pack.states.idle[0]
  let current = home
  let paused = false
  let index = 0
  function show() {
    clearTimeout(timer)
    if (lifetime.aborted) return
    const animation = pack.animations[current]
    const { frames, cols, box, sheet } = animation
    if (image.dataset.sheet !== sheet) {
      const url = raster(detail.assets[sheet])
      if (!url) throw new Error("workshop_bad_pack")
      image.dataset.sheet = sheet
      image.src = url
      Object.assign(cell.style, {
        width: `${(box.w / w) * 100}%`,
        height: `${(box.h / h) * 100}%`,
        left: `${(box.x / w) * 100}%`,
        top: `${(box.y / h) * 100}%`,
      })
      image.style.width = `${cols * 100}%`
    }
    const frame = frames[index]
    image.style.left = `${-(frame.i % cols) * 100}%`
    image.style.top = `${-Math.floor(frame.i / cols) * 100}%`
    if (document.hidden || reduced.matches || paused) return
    timer = window.setTimeout(() => {
      index++
      if (index === frames.length) {
        if (current === home && animation.loop === false) {
          index--
          return
        }
        current = home
        index = 0
      }
      show()
    }, frame.ms)
  }
  function play(name: string, mode: "state" | "once" | "mood" = "state") {
    const states = pack.states[name]
    const tier = name === "working" ? pack.tiers?.working?.find(tier => tier.min === 1) : undefined
    const reaction = mode === "mood" ? undefined : pack.reactions?.[name]
    const action = typeof reaction === "string" ? reaction : reaction?.[0]
    current = tier?.anim ?? states?.[0] ?? action ?? pack.states.idle[0]
    if (mode !== "once") home = current
    // Pink Fish enters a state through a one-pass animation before its loop.
    if (mode === "mood" && name !== "idle" && !paused && !reduced.matches) {
      const bonus = pack.bonus?.[name]
      const choices = bonus?.anims ?? states?.slice(1)
      if (choices?.length && Math.random() < (bonus?.chance ?? 1 / 3))
        current = choices[Math.floor(Math.random() * choices.length)]
    }
    index = 0
    show()
  }
  function pause(value: boolean) {
    paused = value
    show()
  }
  document.addEventListener("visibilitychange", show, { signal: lifetime })
  reduced.addEventListener(
    "change",
    () => {
      index = 0
      show()
    },
    { signal: lifetime },
  )
  lifetime.addEventListener("abort", () => clearTimeout(timer), { once: true })
  show()
  return { stage, play, pause, pack, reduced }
}

export function petPreview(detail: Detail, dialog: HTMLDialogElement) {
  const lifetime = new AbortController()
  dialog.addEventListener("close", () => lifetime.abort(), { once: true })
  const { stage, play, pause, pack } = sprite(detail, lifetime.signal)
  const root = el("div", "ws-pet-demo")
  const controls = row()
  const effects: Record<string, string> = {
    idle: tr("待机"),
    thinking: tr("思考"),
    working: tr("工作"),
    attention: tr("开心"),
    notification: tr("招呼"),
    sleeping: tr("睡觉"),
    roam: tr("漫步"),
    waking: tr("醒来"),
    error: tr("难过"),
    carrying: tr("搬运"),
    sweeping: tr("清扫"),
    juggling: tr("忙碌"),
  }
  for (const [name, values] of Object.entries(pack.states)) {
    if (!values.length) continue
    const b = button(effects[name] || name)
    b.setAttribute("aria-pressed", String(name === "idle"))
    b.onclick = () => {
      play(name)
      for (const item of controls.querySelectorAll("[aria-pressed]"))
        item.setAttribute("aria-pressed", String(item === b))
    }
    controls.append(b)
  }
  const stop = button(tr("暂停"))
  let stopped = false
  stop.onclick = () => {
    stopped = !stopped
    pause(stopped)
    stop.textContent = stopped ? tr("播放") : tr("暂停")
  }
  if (!matchMedia("(prefers-reduced-motion: reduce)").matches) controls.append(stop)
  else controls.append(el("small", "", tr("已按系统设置显示静态画面。")))
  root.append(stage, controls)
  return root
}

let pet: { lifetime: AbortController; overlay: ReturnType<typeof petOverlay> } | undefined

export function setPet(detail: Detail | undefined, manage: () => void) {
  pet?.lifetime.abort()
  if (!detail) {
    pet?.overlay?.remove()
    pet = undefined
    return
  }
  const lifetime = new AbortController()
  const { signal } = lifetime
  const { stage, play, pause, pack, reduced } = sprite(detail, signal)
  const floating = button("", undefined, "ws-friend")
  const relabel = () => {
    const label = titleOf(detail.entry)
    floating.setAttribute("aria-label", tr("{0} · 桌宠设置", label))
    floating.title = tr("{0} · 拖动调整位置，点击互动", label)
  }
  relabel()
  document.addEventListener("dsh:language", relabel, { signal })
  floating.append(stage)
  document.body.append(floating)
  signal.addEventListener("abort", () => floating.remove(), { once: true })
  let size = Number(localStorage.getItem("dsh-go.pet.size")) || 86
  let position = localStorage.getItem("dsh-go.pet.position")?.split(",").map(Number)
  let still = localStorage.getItem("dsh-go.pet.paused") === "1"
  const chat = document.querySelector(".chat")
  const dock = chat?.querySelector(".dock")
  const jump = dock?.querySelector(":scope > .icon-button")
  function resize() {
    floating.style.width = `${Math.min(size, (size * pack.canvas.w) / pack.canvas.h)}px`
    floating.style.left = position
      ? `${position[0] * Math.max(0, window.innerWidth - floating.offsetWidth)}px`
      : ""
    const { left, right } = floating.getBoundingClientRect()
    let floor = window.innerHeight
    for (const target of [dock, jump]) {
      const rect = target?.getBoundingClientRect()
      if (rect?.width && right > rect.left && left < rect.right) floor = Math.min(floor, rect.top - 6)
    }
    const height = floating.offsetHeight
    floating.classList.toggle("crowded", !!chat && floor - height < chat.getBoundingClientRect().top)
    // A taller composer only moves the pet temporarily. Keep the user's window-relative position.
    let bottom = position && (1 - position[1]) * Math.max(0, window.innerHeight - height)
    if (floor < window.innerHeight) bottom = Math.max(bottom ?? 0, window.innerHeight - floor)
    floating.style.setProperty("--ws-bottom", bottom === undefined ? "" : `${bottom}px`)
  }
  if (chat && dock) {
    const observer = new ResizeObserver(resize)
    for (const target of [chat, chat.querySelector(".chat-scroll"), dock, jump])
      if (target) observer.observe(target)
    chat.addEventListener("scroll", resize, { signal })
    signal.addEventListener("abort", () => observer.disconnect(), { once: true })
  }
  resize()
  pause(still)
  window.addEventListener("resize", resize, { signal })

  let drag: { x: number; y: number; left: number; top: number } | undefined
  let moved = false
  let overlay: ReturnType<typeof petOverlay>
  const activity = followPet(signal, pack.timings, name => {
    if (!drag || !moved) play(name, "mood")
    overlay?.sync()
  })
  overlay = petOverlay(signal, () => ({ size, paused: still || reduced.matches, mood: activity() }))
  pet = { lifetime, overlay }
  if (overlay) reduced.addEventListener("change", overlay.sync, { signal })
  floating.onpointerdown = e => {
    if (!e.isPrimary || e.button !== 0) return
    moved = false
    const { left, top } = floating.getBoundingClientRect()
    drag = { x: e.clientX, y: e.clientY, left, top }
    floating.setPointerCapture(e.pointerId)
  }
  floating.onpointermove = e => {
    if (!drag || !e.isPrimary) return
    const dx = e.clientX - drag.x,
      dy = e.clientY - drag.y
    if (!moved && Math.hypot(dx, dy) < 5) return
    if (!moved) play("drag")
    moved = true
    const fraction = (n: number, max: number) => Math.max(0, Math.min(1, n / Math.max(1, max)))
    position = [
      fraction(drag.left + dx, window.innerWidth - floating.offsetWidth),
      fraction(drag.top + dy, window.innerHeight - floating.offsetHeight),
    ]
    resize()
  }
  floating.onlostpointercapture = () => {
    drag = undefined
    if (moved && position) {
      localStorage.setItem("dsh-go.pet.position", position.join(","))
      play(activity())
    }
  }

  floating.onclick = e => {
    if (moved && e.detail) return
    play("tapLeft", "once")
    const dialog = modal(titleOf(detail.entry))
    const controls = row()
    for (const [value, text] of [
      [60, tr("小")],
      [86, tr("中")],
      [120, tr("大")],
    ] as const) {
      const item = button(text)
      item.setAttribute("aria-pressed", String(size === value))
      item.onclick = () => {
        if (size === value) return
        size = value
        localStorage.setItem("dsh-go.pet.size", String(value))
        resize()
        overlay?.sync()
        for (const b of controls.querySelectorAll("button")) b.setAttribute("aria-pressed", String(item === b))
      }
      controls.append(item)
    }
    const reset = action(tr("重置位置"), () => {
      position = undefined
      localStorage.removeItem("dsh-go.pet.position")
      resize()
    })
    const animate = action(still ? tr("恢复动作") : tr("暂停动作"), () => {
      still = !still
      localStorage.setItem("dsh-go.pet.paused", still ? "1" : "0")
      pause(still)
      overlay?.sync()
      dialog.close()
    })
    const manageButton = action(
      tr("管理桌宠"),
      () => {
        dialog.close()
        manage()
      },
      "primary",
    )
    dialog.classList.add("ws-detail")
    dialog.append(
      el("p", "", tr("拖动桌宠可调整位置。工作时它会跟随当前对话的状态。")),
      controls,
      row(reset, animate, manageButton),
    )
    dialog.showModal()
    overlay?.attach(dialog)
  }
}
