import { requestID } from "./requestID"
import { Events, System } from "@wailsio/runtime"
import * as service from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Session,
  TurnArtifacts,
  TurnBoundary,
  TurnMark,
  Image,
  Message,
  Answer as WireAnswer,
  MCPServer,
  MCPSettings as WireMCPSettings,
  ProviderModel,
  ProviderDraft as WireProviderDraft,
  ProviderProfile as WireProviderProfile,
  ProviderSettings as WireProviderSettings,
} from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"

export type { Session, Image, Message, ProviderModel, MCPServer }
export type MCPSettings = Omit<WireMCPSettings, "servers"> & { servers: MCPServer[] }

function mcpSettings(value: WireMCPSettings): MCPSettings {
  return { ...value, servers: value.servers ?? [] }
}

export type ProviderDraft = Omit<WireProviderDraft, "models"> & { models: ProviderModel[] }
export type ProviderProfile = Omit<WireProviderProfile, "models"> & { models: ProviderModel[] }
export type ProviderSettings = Omit<WireProviderSettings, "providers"> & { providers: ProviderProfile[] }

function providerSettings(value: WireProviderSettings): ProviderSettings {
  return {
    ...value,
    providers: (value.providers ?? []).map(profile => ({ ...profile, models: profile.models ?? [] })),
  }
}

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
  intent?: { kind: string }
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
  pulse?: import("./runPulse").RunPulse
  compacting?: boolean
  artifacts?: TurnArtifacts[] | null
  turns?: TurnBoundary[] | null
  marks?: TurnMark[] | null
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
    | "pulse"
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
  purpose?: string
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
  watchPair: service.WatchPair,
  reconnectPair: service.ReconnectPair,
  backup: service.Backup,
  savedComputers: async () => (await service.SavedComputers()) ?? [],
  connectSaved: service.ConnectSaved,
  connectPetComputer: service.ConnectPetComputer,
  readComputerSettings: service.ReadComputerSettings,
  saveComputerSettings: service.SaveComputerSettings,
  forgetComputer: service.ForgetComputer,
  get hasSystemVoice() {
    return import.meta.env.MODE !== "ohos" && System.IsIOS()
  },
  get callPlatform() {
    if (import.meta.env.MODE === "ohos") return window.dshBridge ? "ohos" : undefined
    return System.IsIOS() ? "ios" : undefined
  },
  onCallAudio: (receive: (message: string) => void) =>
    Events.On("voice:call", event => receive(event.data)),
  callAudio: service.SpeechCallControl,
  hasMobileEngine: service.HasMobileEngine,
  mobileEngine: async (action: string) => (await service.MobileEngine(action))!,
  connectMobile: service.ConnectMobile,
  disconnect: service.Disconnect,
  sessions: async (): Promise<Session[]> => (await service.Sessions()) ?? [],
  create: (cwd = "", workspaceID = "") => service.Create(cwd, workspaceID),
  createWithPreset: service.CreateWithPreset,
  createNewChat: service.CreateNewChat,
  archiveSessions: service.ArchiveSessions,
  unarchiveSession: service.UnarchiveSession,
  setSessionsPinned: service.SetSessionsPinned,
  applyChatOption: service.ApplyChatOption,
  rename: service.Rename,
  fork: service.Fork,
  forkPrompt: service.ForkPrompt,
  previewLegacyReplyVersions: service.PreviewLegacyReplyVersions,
  applyLegacyReplyVersions: service.ApplyLegacyReplyVersions,
  replyVersions: service.ReplyVersions,
  onReplyVersions: (changed: (connection: string) => void) =>
    Events.On("reply-versions", event => changed(event.data.connection)),
  continueConversation: service.ContinueConversation,
  previewAttachment: service.PreviewAttachment,
  previewArtifact: service.PreviewArtifact,
  downloadArtifact: service.DownloadArtifact,
  openArtifact: service.OpenArtifact,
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
  sessionCreatedAt: service.SessionCreatedAt,
  previewLegacySessionFolders: service.PreviewLegacySessionFolders,
  applyLegacySessionFolders: service.ApplyLegacySessionFolders,
  loadSessionFolders: service.LoadSessionFolders,
  saveSessionFolders: service.SaveSessionFolders,
  loadSessionSeen: service.LoadSessionSeen,
  saveSessionSeen: service.SaveSessionSeen,
  previewLegacyUnread: service.PreviewLegacyUnread,
  applyLegacyUnread: service.ApplyLegacyUnread,
  loadWorkspaceSelection: service.LoadWorkspaceSelection,
  saveWorkspaceSelection: service.SaveWorkspaceSelection,
  previewLegacyWorkspaceOrganization: service.PreviewLegacyWorkspaceOrganization,
  applyLegacyWorkspaceOrganization: service.ApplyLegacyWorkspaceOrganization,
  previewLegacyDraft: service.PreviewLegacyDraft,
  loadDrafts: service.LoadDrafts,
  saveDrafts: service.SaveDrafts,
  saveLastSession: service.SaveLastSession,
  send: (id: string, text: string, requestID: string, images: Image[] = []) =>
    service.Send(id, text, requestID, images),
  promptConnection: service.PromptConnection,
  stagePromptFile: service.StagePromptFile,
  discardPromptFile: service.DiscardPromptFile,
  sendWithFiles: service.SendWithFiles,
  sendDuringTurn: service.SendDuringTurn,
  respond: (eventID: string, decision: string, answers: Answer[] = []) =>
    service.Respond(eventID, decision, answers),
  cancel: service.CancelTurn,
  onChat: (callback: (event: ChatEvent) => void) => Events.On("chat", e => callback(e.data)),
  engine: service.Engine,
  mcpSettings: (connection: string) => service.MCPSettings(connection).then(mcpSettings),
  createMCPServer: (connection: string, revision: number, name: string, address: string) =>
    service.CreateMCPServer(connection, revision, name, address).then(mcpSettings),
  setMCPServerEnabled: (connection: string, revision: number, name: string, enabled: boolean) =>
    service.SetMCPServerEnabled(connection, revision, name, enabled).then(mcpSettings),
  removeMCPServer: (connection: string, revision: number, name: string) =>
    service.RemoveMCPServer(connection, revision, name).then(mcpSettings),
  probeMCPServer: async (connection: string, name: string) => {
    const result = await service.ProbeMCPServer(connection, name)
    return { ...result, toolNames: result.toolNames ?? [] }
  },
  restartMCPServer: service.RestartMCPServer,
  credential: service.Credential,
  readPermissionDefaults: service.ReadPermissionDefaults,
  setPermissionDefault: service.SetPermissionDefault,
  providers: (connection: string) => service.Providers(connection).then(providerSettings),
  discoverProvider: async (connection: string, api: string, baseURL: string, key: string) => {
    const result = await service.DiscoverProvider(connection, api, baseURL, key)
    return { ...result, models: result.models ?? [] }
  },
  createProvider: (connection: string, revision: number, draft: ProviderDraft) =>
    service.CreateProvider(connection, revision, draft).then(providerSettings),
  setProviderKey: (connection: string, revision: number, id: string, key: string) =>
    service.SetProviderKey(connection, revision, id, key).then(providerSettings),
  removeProviderKey: (connection: string, revision: number, id: string) =>
    service.RemoveProviderKey(connection, revision, id).then(providerSettings),
  removeProvider: (connection: string, revision: number, id: string) =>
    service.RemoveProvider(connection, revision, id).then(providerSettings),
  saveConversation: service.SaveConversation,
  saveReplay: service.SaveReplay,
  publishHosted: service.PublishHosted,
  openHosted: service.OpenHosted,
  hostedLinks: service.HostedLinks,
  copyHosted: service.CopyHosted,
  deleteHosted: service.DeleteHosted,
  undoDeleteHosted: service.UndoDeleteHosted,
  decodeReplay: service.DecodeReplay,
  openReplay: service.OpenReplay,
  pendingReplay: service.PendingReplay,
  resolveReplay: service.ResolveReplay,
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
