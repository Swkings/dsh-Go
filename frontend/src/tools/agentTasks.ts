import { maskSecrets } from "../privacy"
import type { Frame } from "./agentTranscript"
import type { Preview } from "./agentPreview"

type Base = { id: string; revision?: number; label: string; status: string; kind?: string; summary?: string }
export type Job = Base & { type: "task"; background: boolean; error?: string; output: string }
export type Lane = Base & {
  type: "lane"
  call: string
  parent?: string
  model?: string
  lastTool?: string
  tokens?: number
  tools?: number
  duration?: number
  messages: Map<string, Preview["messages"][number]>
  completed: Set<string>
}
export type Activity = Job | Lane

export function visibleText(text?: string) {
  return typeof text === "string"
    ? maskSecrets(
        text.replace(/<dsh-note>[\s\S]*?(?:<\/dsh-note>|$)|<think>[\s\S]*?(?:<\/think>|$)/gi, ""),
      ).replace(/\bBearer\s+\S+/gi, "Bearer ••••••")
    : ""
}

export function running(item: Activity) {
  return item.status === "running" || (item.type === "task" && item.status === "pending")
}

// Subagent turns must not settle the main turn. Keep their live text and tool
// names only, with the same read-only boundaries as a saved transcript.
function message(lane: Lane, e: Frame) {
  const rows = lane.messages
  const attempt = "a." + e.attemptId
  switch (e.type) {
    case "user.message":
      if (!e.source || e.source === "user") rows.set("u." + e.id, { role: "user", text: e.text || "" })
      break
    case "assistant.delta":
      if (!lane.completed.has(attempt) && e.delta.kind === "text")
        rows.set(attempt, { role: "assistant", text: (rows.get(attempt)?.text || "") + e.delta.text })
      break
    case "assistant.message": {
      const text = e.blocks
        ? (e.blocks as Frame[])
            .filter(b => b.type === "text")
            .map(b => b.text)
            .join("")
        : e.text
      if (text && !(e.canonical === false && rows.get(attempt)?.text))
        rows.set(attempt, { role: "assistant", text })
      lane.completed.add(attempt)
      break
    }
    case "tool.call":
      if (e.name) rows.set("t." + e.callId, { role: "tool", text: e.name })
      break
  }
}

function newLane(call: string): Lane {
  return { type: "lane", call, id: "", label: "", status: "unknown", messages: new Map(), completed: new Set() }
}

export class AgentTasks {
  private jobs = new Map<string, Job>()
  private lanes = new Map<string, Lane>()
  private calls = new Map<string, string>()
  version = 0

  accept(e: Frame) {
    // Outstanding approval requests keep their one live control in the main chat.
    const type: string = e.type
    if (typeof type !== "string" || type.startsWith("question.") || type.startsWith("permission.")) return false
    if (type.startsWith("subagent.")) {
      const call = this.calls.get(e.agentId) ?? e.agentId
      if (type === "subagent.start") {
        const key = e.parentCallId ?? call
        if (key !== call && this.calls.has(e.agentId)) this.lanes.delete(call)
        const lane = this.lanes.get(key) ?? newLane(key)
        if (lane.id) this.calls.delete(lane.id)
        this.lanes.set(key, {
          ...lane,
          id: e.agentId,
          revision: e.taskRevision,
          parent: e.parentAgentId,
          label: e.description,
          kind: e.kind,
          model: e.model,
          status: "running",
        })
        this.calls.set(e.agentId, key)
      } else {
        const lane = this.lanes.get(call)
        if (lane) {
          if (type === "subagent.end") lane.status = e.status ?? "unknown"
          lane.summary = e.summary ?? lane.summary
          lane.lastTool = e.lastTool ?? lane.lastTool
          lane.tokens = e.usage?.total ?? lane.tokens
          lane.tools = e.usage?.toolUses ?? lane.tools
          lane.duration = e.usage?.durationMs ?? lane.duration
        }
      }
    } else if (e.parentCallId != null) {
      const key = e.parentCallId
      const lane = this.lanes.get(key) ?? newLane(key)
      message(lane, e)
      if (lane.messages.size) this.lanes.set(key, lane)
    } else if (type === "tasks.snapshot") {
      const live = new Set(e.taskIds)
      for (const job of this.jobs.values()) if (running(job) && !live.has(job.id)) job.status = "completed"
    } else if (type === "task.start") {
      const id = e.taskId
      if (e.hidden) this.jobs.delete(id)
      else
        this.jobs.set(id, {
          type: "task",
          id,
          revision: e.taskRevision,
          label: e.description,
          kind: e.kind ?? "shell",
          status: "running",
          background: e.background !== false,
          output: "",
        })
    } else if (type.startsWith("task.")) {
      const job = this.jobs.get(e.taskId)
      if (job) {
        switch (type) {
          case "task.update": {
            const patch = e.patch
            job.status = patch.status ?? job.status
            job.label = patch.description ?? job.label
            job.summary = patch.progress ?? job.summary
            job.error = patch.error ?? job.error
            job.background = patch.background ?? job.background
            break
          }
          case "task.end":
            job.status = e.status ?? "completed"
            job.summary = e.summary ?? job.summary
            break
          case "task.output": {
            const full = job.output + (e.text ?? "")
            job.output = full.length > 65536 ? visibleText(full).slice(-65536) : full
            break
          }
        }
      }
    } else return false
    this.version++
    return true
  }

  current(item: Activity) {
    return item.type === "lane"
      ? this.lanes.get(item.call) === item
      : this.jobs.get(item.id) === item && item.background
  }

  get jobsInOrder() {
    const jobs = [...this.jobs.values()].filter(job => job.background)
    return [...jobs.filter(running), ...jobs.filter(job => !running(job)).reverse()]
  }

  get laneTree() {
    const children = new Map<Lane | undefined, Lane[]>()
    for (const lane of this.lanes.values()) {
      const sender = lane.parent ? this.lanes.get(this.calls.get(lane.parent) ?? lane.parent) : undefined
      const parent = sender === lane ? undefined : sender
      if (!children.has(parent)) children.set(parent, [])
      children.get(parent)!.push(lane)
    }
    const rows: { lane: Lane; depth: number }[] = []
    function walk(parent: Lane | undefined, depth: number) {
      for (const lane of children.get(parent) ?? []) {
        rows.push({ lane, depth })
        if (depth < 8) walk(lane, depth + 1)
      }
    }
    walk(undefined, 0)
    return rows
  }
}
