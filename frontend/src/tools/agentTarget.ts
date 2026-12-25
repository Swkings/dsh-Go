import { tr } from "../i18n"
import { agent, onAgent } from "../api"

export type AgentTarget = { agent: typeof agent; onAgent: typeof onAgent; peer?: string }

export const localAgent: AgentTarget = {
  agent,
  onAgent: receive =>
    onAgent(event => {
      if (!event.paired) receive(event)
    }),
}

export function remoteAgent(id: string, name: string): AgentTarget {
  return {
    peer: name || tr("配对电脑"),
    agent: (op, args = {}) => agent("paired", { id, op, args }),
    onAgent: receive =>
      onAgent(event => {
        if (event.paired === id) receive(event.data)
      }),
  }
}
