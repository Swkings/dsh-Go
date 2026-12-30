import type { WorkspacePicker } from "./workspacePicker"
import type { WorkspaceFeed } from "./workspaceFeed"
import type { MobileStop } from "./tools/mobileStop"
import type { IconNode } from "lucide"

export interface ToolContext {
  workspaces: WorkspaceFeed
  workspacePicker?: WorkspacePicker
  host?: string
  sessionID?: string
  selectedWorkspace?: () => { id: string; label: string } | undefined
  connected: boolean
  connectedMobile: boolean
  mobileStop?: MobileStop
  connectedCloud: boolean
  open: (id: string) => void
  notify: (text: string) => void
  connectLocal: () => Promise<void>
  connectMobile: () => Promise<void>
  connectCloud: (id: string, fingerprint: string) => Promise<void>
  cloudDisconnected: () => void
  connectSaved: (id: string, find: boolean) => Promise<void>
  connectPair: (
    link: string,
    name: string,
    relayToken: string,
    remember: boolean,
    fingerprint?: string,
  ) => Promise<void>
  connectSSH: (
    launchURL: string,
    address: string,
    user: string,
    password: string,
    mode?: "managed",
  ) => Promise<void>
  connect: (launchURL: string) => Promise<void>
  disconnect: () => Promise<void>
  useSkill?: (name: string, sessionID: string, workspaceID?: string) => void
  usePrompt: (text: string) => void
  openSession: (id: string) => void
}

export interface Tool {
  id: string
  label: string
  icon: IconNode
  group?: string
  requiresConnection?: boolean
  mount: (root: HTMLElement, ctx: ToolContext, relabel?: boolean) => void | (() => void)
}
