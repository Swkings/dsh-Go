import { requestID } from "./requestID"
import { Events } from "@wailsio/runtime"
import * as service from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Session,
  Image,
  Message,
  Answer as WireAnswer,
} from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"

export type { Session, Image, Message }
export type { ChatSetup } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
export type Answer = WireAnswer & { selected: string[] }
export interface SessionUsage {
  uncachedInput?: number
  output?: number
  cacheRead?: number
  cacheWrite?: number
  pressureTokens?: number
  projectedTokens?: number
  contextWindow?: number
  systemTokens?: number
  toolsTokens?: number
  messageTokens?: number
  turns?: number
  llmMs?: number
  toolMs?: number
}
export interface Question {
  id: string
  question: string
  detail?: string
  header?: string
  options?: { label: string; description?: string }[]
  multiSelect?: boolean
}
export interface TodoItem {
  content: string
  status: "completed" | "in_progress" | "pending"
}
export interface ChatEvent {
  sessionId: string
  type:
    | "reset"
    | "snapshot"
    | "append"
    | "draft"
    | "approval"
    | "question"
    | "resolved"
    | "status"
    | "activity"
    | "inbox"
    | "commands"
    | "error"
    | "disconnected"
    | "timeline"
    | "usage"
    | "todos"
    | "continuation"
  messages?: Message[]
  scope?: string
  timeline?: unknown
  timelineEditable?: boolean
  usage?: SessionUsage
  todos?: TodoItem[]
  continuation?: number
  subagent?: boolean
  cursor?: number
  beforeSeq?: number
  hasMore?: boolean
  message?: Message
  eventId?: string
  callId?: string
  displayReason?: Record<string, string>
  approval?: { command?: string; path?: string; description?: string }
  reason?: string
  toolName?: string
  questions?: Question[]
  running?: boolean
  toolActive?: boolean
  turnEnd?: "done" | "failed" | "stopped"
  text?: string
}

export const api = {
  connect: service.Connect,
  connectLocal: service.ConnectLocal,
  connectSSH: service.ConnectSSH,
  connectManagedSSH: service.ConnectManagedSSH,
  connectPair: (link: string, name: string, relay: string, remember: boolean, fingerprint?: string) =>
    fingerprint
      ? service.ConnectLegacyPair(link, name, relay, remember, fingerprint)
      : service.ConnectPair(link, name, relay, remember),
  previewLegacyComputers: service.PreviewLegacyComputers,
  connectCloud: service.ConnectCloud,
  reconnectCloud: service.ReconnectCloud,
  watchCloud: service.WatchCloud,
  backup: service.Backup,
  savedComputers: async () => (await service.SavedComputers()) ?? [],
  connectSaved: service.ConnectSaved,
  forgetComputer: service.ForgetComputer,
  hasMobileEngine: service.HasMobileEngine,
  mobileEngine: async (action: string) => (await service.MobileEngine(action))!,
  connectMobile: service.ConnectMobile,
  disconnect: service.Disconnect,
  sessions: async (): Promise<Session[]> => (await service.Sessions()) ?? [],
  create: (cwd = "", workspaceID = "") => service.Create(cwd, workspaceID),
  createWithPreset: service.CreateWithPreset,
  applyChatOption: service.ApplyChatOption,
  rename: service.Rename,
  fork: service.Fork,
  forkPrompt: service.ForkPrompt,
  replyVersions: service.ReplyVersions,
  onReplyVersions: (changed: (connection: string) => void) =>
    Events.On("reply-versions", event => changed(event.data.connection)),
  continueConversation: service.ContinueConversation,
  previewAttachment: service.PreviewAttachment,
  searchSessions: service.SearchSessions,
  delete: service.Delete,
  canDelete: service.CanDelete,
  watch: service.Watch,
  inbox: service.SessionInbox,
  updateInbox: service.UpdateInbox,
  history: service.History,
  commands: (id: string, scope: string) => service.Commands(id, scope).then(rows => rows ?? []),
  executeCommand: service.ExecuteCommand,
  compaction: service.Compaction,
  unwatch: service.Unwatch,
  loadDrafts: service.LoadDrafts,
  saveDrafts: service.SaveDrafts,
  send: (id: string, text: string, requestID: string, images: Image[] = []) =>
    service.Send(id, text, requestID, images),
  promptConnection: service.PromptConnection,
  stagePromptFile: service.StagePromptFile,
  discardPromptFile: service.DiscardPromptFile,
  sendWithFiles: service.SendWithFiles,
  sendDuringTurn: service.SendDuringTurn,
  respond: (eventID: string, decision: string, answers: Answer[] = []) =>
    service.Respond(eventID, decision, answers),
  cancel: service.Cancel,
  onChat: (callback: (event: ChatEvent) => void) => Events.On("chat", e => callback(e.data)),
  engine: service.Engine,
  credential: service.Credential,
  saveConversation: service.SaveConversation,
  saveReplay: service.SaveReplay,
  publishHosted: service.PublishHosted,
  openHosted: service.OpenHosted,
  hostedLinks: service.HostedLinks,
  copyHosted: service.CopyHosted,
  deleteHosted: service.DeleteHosted,
  decodeReplay: service.DecodeReplay,
  openReplay: service.OpenReplay,
  remote: async (command: Params = {}) => (await service.Remote(command)) as Record<string, any>,
  gateway: service.Gateway,
  terminalInput: service.TerminalInput,
}

type Params = Record<string, unknown>
export async function agent<T = Record<string, any>>(op: string, args: Params = {}) {
  return (await service.Agent(op, args)) as T
}
export function onAgent(callback: (data: Record<string, any>) => void) {
  return Events.On("agent", e => callback(e.data))
}

export async function rpc<T = any>(method: string, args: Params = {}): Promise<T> {
  return await service.Tool(method, args)
}

export function subscribe<T = any>(
  method: string,
  args: Params,
  next: (value: T) => void,
  fail: (message: string) => void,
  id = requestID(),
  done?: () => void,
) {
  let active = true
  const off = Events.On("tool:" + id, ({ data }) => {
    if (!active) return
    if (data.done) {
      active = false
      off()
      if (data.error) fail(data.error)
      else done?.()
    } else next(data.value)
  })
  const started = service.Subscribe(id, method, args).catch(error => {
    if (active) fail(error.message)
    active = false
    off()
  })
  return () => {
    if (!active) return
    active = false
    off()
    // A fast navigation away may happen before the Go service registers the stream.
    void started.then(() => service.Unsubscribe(id)).catch(error => fail(error.message))
  }
}
