import { translatedLabels, tr } from "../i18n"
import { el } from "../ui"

const reactions = translatedLabels({
  hug: "唔……抱抱。",
  pat: "唔，好舒服。",
  tease: "别闹了，头都晕了。",
  shake: "头好晕……世界在转。",
  head: "怎么啦？",
  face: "别戳脸啦。",
  body: "哎，吓我一跳。",
  legs: "地上有什么吗？",
  tail: "呀，好痒。",
  snack: "啊呜——好吃！",
  play: "嘿，接住啦！",
  rest: "那我在这儿靠一会儿。",
})

// Keep the same first-match rule and marker precedence as tavern_live2d.dart.
const feelings: Record<string, RegExp> = {
  happy: /笑|开心|高兴|欣喜|雀跃|\bsmil|\blaugh|\bgrin|\bgiggl/i,
  shy: /脸红|害羞|羞涩|红了脸|耳根.{0,2}红|\bblush/i,
  surprised: /惊讶|吃惊|愣住|一愣|诧异|瞪大|\bgasp|\bsurprised|\bstartled/i,
  angry: /生气|愤怒|恼火|发火|怒|\bangry|\bglare/i,
  sad: /哭|泪|难过|伤心|哽咽|\bcr(y|ies|ied)\b|\btears|\bsob/i,
  worried: /担心|不安|紧张|忧虑|\bworr|\bnervous|\banxious/i,
  confused: /疑惑|困惑|歪头|不解|茫然|\bconfus|\bpuzzl|\bfrown/i,
}

export function stageLine(text: string) {
  const tag = /[ \t]*[\[【]\s*(?:表情|情绪|expression|emotion)\s*[:：]\s*([^\]】\n]{1,32}?)\s*[\]】]/gi
  const first = tag.exec(text)
  if (!first) return { text, marker: "" }
  const lines = text.split("\n").flatMap(line => {
    const body = line.replace(tag, "").trimEnd()
    return !body && line.trim() ? [] : [body]
  })
  return {
    text: lines
      .join("\n")
      .replace(/\n{3,}/g, "\n\n")
      .trim(),
    marker: first[1].trim(),
  }
}

function emotion(text: string) {
  const plain = text.replace(/冷笑|嘲笑|苦笑|讥笑|干笑|皮笑肉不笑|sneer/gi, "")
  let first = Infinity
  let found: string | undefined
  for (const [name, words] of Object.entries(feelings)) {
    const index = plain.search(words)
    if (index >= 0 && index < first) {
      found = name
      first = index
    }
  }
  return found
}

export interface Vitals {
  valence: number
  energy: number
  closeness: number
  activity: string
  activityUntil: number | null
}

export function liveStage(status: HTMLElement, failure: () => void, interact?: (type: string) => Promise<void>) {
  const screen = el("div", "live2d-screen")
  let channel: MessageChannel | undefined
  let timer: number | undefined
  let ready = false
  let project = () => {}

  function send(command: object) {
    if (ready) channel?.port1.postMessage(command)
  }

  const visibility = () => send({ type: document.hidden ? "pause" : "resume" })
  function stop() {
    ready = false
    clearTimeout(timer)
    document.removeEventListener("visibilitychange", visibility)
    channel?.port1.close()
    channel?.port2.close()
    channel = undefined
    screen.replaceChildren()
    status.textContent = ""
  }

  function start(url: string) {
    // The package has no right to supply a URL. Only the Go loopback stage
    // gets a port. No same-origin access, global message handler or bridge.
    if (!/^http:\/\/127\.0\.0\.1:\d+\/[^/?#\\]+\/app\/index\.html(?:\?bare=1)?$/.test(url))
      throw new Error("live2d/unavailable")
    const frame = el("iframe")
    frame.title = tr("Live2D 舞台")
    frame.referrerPolicy = "no-referrer"
    frame.setAttribute("sandbox", "allow-scripts")
    const link = (channel = new MessageChannel())
    const current = () => channel === link
    const fail = () => {
      if (current()) failure()
    }
    frame.onerror = fail
    frame.onload = () => {
      if (!current()) return
      frame.onload = fail
      frame.contentWindow!.postMessage("dsh:live2d", "*", [link.port2])
    }
    link.port1.onmessage = ({ data }) => {
      if (!current() || !data) return
      if (data.type === "error") return fail()
      if (data.type === "ready" && !ready) {
        clearTimeout(timer)
        ready = true
        frame.classList.add("ready")
        status.textContent = ""
        project()
        if (document.hidden) visibility()
        return
      }
      if (!ready || !interact || document.hidden) return
      let response: string | undefined
      let event: string | undefined
      if (data.type === "object" && ["snack", "play", "rest"].includes(data.id)) {
        response = reactions[data.id]
        event = data.id
      } else if (data.type === "touch") {
        if (data.kind === "tap" && ["head", "face", "body", "legs", "tail"].includes(data.zone))
          response = reactions[data.zone]
        if (["hug", "pat", "shake", "tease"].includes(data.kind)) response = reactions[data.kind]
        if (data.kind === "pat" || data.kind === "hug") event = "pet"
      }
      if (!response) return
      status.textContent = response
      send({ type: "say", chars: [...response].length })
      if (event) void interact(event)
    }
    link.port1.onmessageerror = fail
    document.addEventListener("visibilitychange", visibility)
    timer = window.setTimeout(fail, 40000)
    frame.src = url
    screen.replaceChildren(frame)
  }

  function update({ valence, energy, closeness, activity, activityUntil }: Vitals, now: () => number) {
    project = () => {
      send({ type: "vitals", valence, energy, closeness })
      const remainingMs = Math.max(0, (activityUntil ?? 0) - now())
      const name = remainingMs && ["snack", "play", "rest"].includes(activity) ? activity : "idle"
      send({ type: "activity", name, remainingMs })
    }
    project()
  }

  function cue(role: "user" | "assistant" | "thinking", text = "", marker = "") {
    const mood = role === "user" ? "listening" : role === "thinking" ? "thinking" : "idle"
    const line = stageLine(role === "assistant" ? text : "")
    marker ||= line.marker
    const token = marker.toLowerCase()
    const name = Object.hasOwn(feelings, token) ? token : (emotion(marker) ?? emotion(line.text))
    const chars = [...line.text].length
    project = () => {
      send({ type: "quiet" })
      send({ type: "mood", mood })
      if (role !== "assistant") return
      send({ type: "say", chars })
      if (name) send({ type: "emotion", name })
    }
    project()
  }

  return { screen, start, stop, update, cue }
}
