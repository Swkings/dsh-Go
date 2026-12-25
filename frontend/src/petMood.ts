type Activity = "idle" | "thinking" | "working"
type Flash = "attention" | "error"
type Mood = Activity | Flash | "notification"
type Outcome = "done" | "failed" | "stopped" | "reset"

export interface PetTimings {
  minDisplay?: Partial<Record<Mood, number>>
  autoReturn?: Partial<Record<Flash, number>>
}

const priority = ["idle", "thinking", "working", "attention", "notification", "error"]
const minimum = { idle: 0, thinking: 1000, working: 1000, attention: 5200, notification: 3200, error: 4800 }

// Keep only levels across pack changes. Turn endings are live events, never replayed.
let activity: Activity = "idle"
let waiting = false
let notify: ((end?: Outcome) => void) | undefined

export function updatePet(next: Activity, pending: boolean, end?: Outcome) {
  if (next === activity && pending === waiting && !end) return
  activity = next
  waiting = pending
  notify?.(end)
}

export function followPet(signal: AbortSignal, timings: PetTimings | undefined, play: (name: Mood) => void) {
  let shown: Mood = "idle"
  let since = 0
  let flash: Flash | undefined
  let done = 0
  let expiry = 0
  let hold = 0

  function render() {
    clearTimeout(hold)
    const next = flash === "error" ? flash : waiting ? "notification" : (flash ?? activity)
    if (shown === next) return
    if (priority.indexOf(next) < priority.indexOf(shown)) {
      const remaining = since + (timings?.minDisplay?.[shown] ?? minimum[shown]) - Date.now()
      if (remaining > 0) {
        hold = window.setTimeout(render, remaining)
        return
      }
    }
    shown = next
    since = Date.now()
    play(shown)
  }

  function show(name: Flash) {
    if (flash === "error" && name === "attention") return
    clearTimeout(expiry)
    flash = name
    expiry = window.setTimeout(() => {
      flash = undefined
      render()
    }, timings?.autoReturn?.[name] ?? minimum[name])
    render()
  }

  function clear() {
    clearTimeout(done)
    clearTimeout(expiry)
    clearTimeout(hold)
    flash = undefined
  }

  signal.addEventListener(
    "abort",
    () => {
      clear()
      notify = undefined
    },
    { once: true },
  )
  notify = end => {
    if (end === "reset") {
      clear()
      shown = "idle"
      play(shown)
      return
    }
    if (activity !== "idle" || end) clearTimeout(done)
    if (end === "done") done = window.setTimeout(() => show("attention"), 1500)
    if (end === "failed") show("error")
    else render()
  }
  render()
  return () => shown
}
