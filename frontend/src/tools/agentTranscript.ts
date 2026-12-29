import { tr } from "../i18n"
import { AgentTasks } from "./agentTasks"
export type Frame = Record<string, any>
type Message = {
  role: "assistant" | "user" | "tool" | "notice"
  text: string
  title?: string
  reasoning?: string
  draft?: boolean
}
type Target = { instanceId: string; turnToken: number }

// Match agent_transcript.dart. Every attempt owns one row even when the final
// message arrives after a stream of deltas or replaces a replayed draft.
export class AgentTranscript {
  readonly tasks = new AgentTasks()
  readonly messages = new Map<string, Message>()
  readonly requests = new Map<string, Frame>()
  target?: Target
  queued = 0
  model = ""
  status = ""
  title = ""

  apply(frame: Frame) {
    const changed = new Set<string>()
    const write = (id: string, value: Message) => {
      this.messages.set(id, value)
      changed.add(id)
    }
    for (const e of frame.events as Frame[]) {
      if (this.tasks.accept(e)) continue
      const attempt = "a." + e.attemptId
      const tool = "t." + e.callId
      switch (e.type) {
        case "session.title":
          this.title = e.title
          break
        case "model.changed":
          this.model = e.model
          break
        case "pending.changed":
          this.queued = e.items?.length || 0
          break
        case "session.status":
          this.status = e.status
          break
        case "user.message":
          if (!["injected", "goal", "notification"].includes(e.source)) {
            write("u." + e.id, { role: "user", text: e.text || (e.images?.length ? tr("[图片]") : "") })
          }
          break
        case "assistant.delta": {
          const old = this.messages.get(attempt)
          const kind: string = e.delta.kind
          if ((old && !old.draft) || (kind !== "text" && kind !== "reasoning")) break
          const draft: Message = old ?? { role: "assistant", text: "", draft: true }
          draft[kind] = (draft[kind] || "") + e.delta.text
          write(attempt, draft)
          break
        }
        case "assistant.message": {
          const join = (type: string) =>
            (e.blocks as Frame[])
              .filter(b => b.type === type)
              .map(b => b.text)
              .join("")
          const old = this.messages.get(attempt)
          const preserve = e.canonical === false && old?.text
          write(attempt, {
            role: "assistant",
            text: preserve ? old.text : join("text"),
            reasoning: preserve ? old.reasoning : join("reasoning"),
          })
          break
        }
        case "assistant.attempt.end": {
          const draft = this.messages.get(attempt)
          if (draft?.draft && e.outcome !== "committed") write(attempt, { ...draft, draft: false })
          break
        }
        case "tool.call":
          write(tool, { role: "tool", title: e.name, text: e.argsJson || "" })
          break
        case "tool.output":
        case "tool.result": {
          const old = this.messages.get(tool)
          const text = e.type === "tool.output" ? (old?.text || "") + e.text : e.errorText || e.text || ""
          write(tool, { role: "tool", title: old?.title || e.name, text })
          break
        }
        case "question.request":
        case "permission.request":
          this.requests.set(e.request.requestId, e)
          break
        case "question.settled":
        case "permission.settled":
          this.requests.delete(e.requestId)
          break
        case "notice":
          if (e.text) write("n." + (e.key ?? this.messages.size), { role: "notice", text: e.text })
          break
        case "turn.end":
          if (e.reason?.kind === "error")
            write("err." + e.turn, { role: "notice", text: e.reason.message || tr("回合失败") })
          break
      }
    }
    this.model = frame.model ?? this.model
    this.title = frame.title ?? this.title
    this.status = frame.status ?? this.status
    this.target =
      frame.activeTurn && frame.instanceId
        ? { instanceId: frame.instanceId, turnToken: frame.activeTurn.turnToken }
        : undefined
    return changed
  }
}
