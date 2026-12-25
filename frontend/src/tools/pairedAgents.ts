import { tr } from "../i18n"
import { agent } from "../api"
import type { Tool } from "../shell"
import { el, errorText } from "../ui"
import { action } from "./common"
import { agents, mountAgents } from "./agents"
import { hive, mountHive } from "./hive"
import { remoteAgent } from "./agentTarget"

function pairedTool(base: Tool, mount: typeof mountAgents): Tool {
  return {
    id: "paired-" + base.id,
    get label() {
      return tr("远端 {0}", base.label)
    },
    icon: base.icon,
    get group() {
      return tr("连接")
    },
    mount(root, ctx) {
      let closed = false
      let cleanup: (() => void) | undefined
      const status = el("p", "muted", tr("正在确认配对电脑…"))
      root.append(status)
      void agent("paired-info")
        .then(({ id, name }) => {
          if (closed) return
          status.remove()
          cleanup = mount(root, ctx, remoteAgent(id, name))
        })
        .catch(error => {
          if (closed) return
          const message = errorText(error)
          status.textContent = message.includes("gateway/pair-required")
            ? tr("请先配对并连接要使用的电脑。")
            : message
          root.append(action(tr("配对电脑"), () => ctx.open("pair"), "primary"))
        })
      return () => {
        closed = true
        cleanup?.()
      }
    },
  }
}

export const pairedAgents = pairedTool(agents, mountAgents)
export const pairedHive = pairedTool(hive, mountHive)
