import type { StepUsage, TurnBoundary, TurnMark } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"

export type Span = {
  kind: "model" | "tool" | "approval" | "question"
  seq: number
  start: number
  duration: number
  first?: number
  usage?: StepUsage | null
  retries?: number
  failed?: boolean
  interrupted?: boolean
}

type Pending = { mark: TurnMark; start: number; waiting?: boolean }

function spansFor(points: TurnMark[], start: number, end: number) {
  const spans: Span[] = []
  const steps = new Map<number, TurnMark>()
  const attempts = new Map<number, number>()
  const retries = new Map<number, number>()
  const tools = new Map<string, Pending>()
  const asks = new Map<string, TurnMark>()
  let boundary = start
  const approval = (mark: TurnMark, at: number, interrupted: boolean) =>
    spans.push({ kind: "approval", seq: mark.seq, start: mark.time, duration: at - mark.time, interrupted })
  const tool = (call: Pending, at: number, result?: TurnMark) =>
    spans.push({
      kind: call.mark.question ? "question" : "tool",
      seq: call.mark.seq,
      start: call.start,
      duration: at - call.start,
      failed: result?.failed,
      interrupted: !result,
    })
  for (const point of points) {
    const { time, seq, first, approval: id, call, step = 0 } = point
    switch (point.kind) {
      case "step/start":
        steps.set(step, point)
        break
      case "assistant/attempt":
        if (first) attempts.set(step, Math.min(first, attempts.get(step) ?? first))
        break
      case "llm/retry":
        retries.set(step, (retries.get(step) ?? 0) + 1)
        break
      case "assistant/message": {
        const from = steps.get(step)?.time ?? boundary
        const earliest = attempts.get(step)
        const token = first && earliest ? Math.min(first, earliest) : (first ?? earliest)
        spans.push({
          kind: "model",
          seq,
          start: from,
          duration: time - from,
          first: token,
          usage: point.usage,
          retries: retries.get(step),
        })
        attempts.delete(step)
        retries.delete(step)
        steps.delete(step)
        boundary = time
        break
      }
      case "tool/call":
        if (call) tools.set(call, { mark: point, start: time })
        break
      case "approval/asked": {
        if (id) asks.set(id, point)
        const pending = call && tools.get(call)
        if (pending) pending.waiting = true
        break
      }
      case "approval/decided": {
        const asked = id && asks.get(id)
        if (!asked) break
        approval(asked, time, false)
        asks.delete(id)
        const pending = asked.call && tools.get(asked.call)
        if (pending) {
          pending.start = time
          pending.waiting = false
        }
        break
      }
      case "tool/result": {
        const pending = call && tools.get(call)
        if (!pending) break
        tools.delete(call)
        if (pending.waiting) {
          for (const [key, asked] of asks) {
            if (asked.call === call) {
              approval(asked, time, true)
              asks.delete(key)
            }
          }
        } else tool(pending, time, point)
        boundary = time
        break
      }
      case "step/end":
      case "user/message":
        boundary = Math.max(boundary, time)
        break
    }
  }
  for (const ask of asks.values()) approval(ask, end, true)
  for (const call of tools.values()) if (!call.waiting) tool(call, end)
  for (const step of steps.values())
    spans.push({ kind: "model", seq: -1, start: step.time, duration: end - step.time, interrupted: true })
  return spans.sort((a, b) => a.start - b.start || a.seq - b.seq)
}

export function traceOf(points: TurnMark[], start: number, end: number) {
  const spans = spansFor(points, start, end)
  let steps = 0,
    model = 0,
    tools = 0,
    waiting = 0,
    generated = 0,
    decoding = 0
  let usage: StepUsage | undefined
  for (const span of spans) {
    if (span.kind === "tool") tools += span.duration
    else if (span.kind !== "model") waiting += span.duration
    else {
      model += span.duration
      if (span.seq >= 0) steps++
      const u = span.usage
      if (!u) continue
      usage ??= { input: 0, read: 0, write: 0, output: 0, reasoning: 0 }
      usage.input += u.input
      usage.read += u.read
      usage.write += u.write
      usage.output += u.output
      usage.reasoning += u.reasoning
      const stop = span.start + span.duration
      if (u.output > 0 && span.first && span.first <= stop) {
        generated += u.output
        decoding += stop - span.first
      }
    }
  }
  // Reasoning is part of output. Parallel spans can exceed wall time.
  const total = usage && usage.input + usage.read + usage.write + usage.output
  const speed = generated && decoding >= 200 ? (generated * 1000) / decoding : undefined
  return { start, duration: end - start, steps, model, tools, waiting, spans, usage, total, speed }
}

export type TurnTrace = ReturnType<typeof traceOf>

export function* turnTraces(edges: TurnBoundary[], marks: TurnMark[]) {
  let first: TurnBoundary | undefined
  let cursor = 0
  for (const edge of edges) {
    if (edge.start) {
      first = edge
      continue
    }
    if (first?.time && edge.time && first.turn > 0 && first.turn === edge.turn) {
      while (cursor < marks.length && marks[cursor].seq <= first.seq) cursor++
      const from = cursor
      while (cursor < marks.length && marks[cursor].seq < edge.seq) cursor++
      yield { first, edge, trace: traceOf(marks.slice(from, cursor), first.time, edge.time) }
    }
    first = undefined
  }
}
