//go:build server && ohos

// The server tag selects Wails' windowless platform. ArkWeb calls the same
// bound methods via N-API without running an HTTP server or opening a port.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Swkings/dsh-Go/internal/desktop"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type request struct {
	ID     string            `json:"id"`
	Method uint32            `json:"method"`
	Args   []json.RawMessage `json:"args"`
	Cancel string            `json:"cancel"`
}

type response struct {
	ID     string `json:"id"`
	Result any    `json:"result"`
	Error  string `json:"error,omitempty"`
}

type event struct {
	Name string `json:"event"`
	Data any    `json:"data"`
}

type bridge struct {
	alerts   *alertChannel
	service  *desktop.Service
	bindings *application.Bindings
	mu       sync.Mutex
	emit     func([]byte)
	native   func([]byte)
	retire   context.CancelFunc
	receipts map[string]chan string
	pending  map[string]context.CancelFunc
	calls    sync.WaitGroup
	filesDir atomic.Pointer[string]
}

// Wails uses the process-wide application for its binding logger. Connections,
// subscriptions and calls belong to one ArkWeb view, never the process.
var initWails = sync.OnceFunc(func() {
	application.New(application.Options{
		Name:                        "DSH Go",
		Logger:                      slog.New(slog.DiscardHandler),
		DisableDefaultSignalHandler: true,
	})
})

func open(emit, native func([]byte), hasEngine bool) (*bridge, error) {
	initWails()
	b := &bridge{emit: emit, bindings: application.NewBindings(nil, nil), pending: make(map[string]context.CancelFunc)}
	ctx, retire := context.WithCancel(context.Background())
	b.retire = retire
	var driver mobile.Driver
	if native != nil {
		b.native = native
		b.receipts = make(map[string]chan string)
		if hasEngine {
			driver = b.engine
		}
	}
	alerts, clicks := b.openAlerts(ctx)
	b.service = desktop.NewWithPlatform(func(name string, data any) { b.deliver(event{name, data}) }, driver, desktop.Platform{
		ChatAlerts:        alerts,
		AlertClicks:       clicks,
		Drafts:            nativeStore{ctx, b, "draft"},
		CompanionLight:    nativeStore{ctx, b, "light"},
		ForegroundNotes:   nativeStore{ctx, b, "notes"},
		Computers:         nativeStore{ctx, b, "pair"},
		SSH:               nativeStore{ctx, b, "ssh"},
		CloudAccount:      nativeStore{ctx, b, "cloud"},
		Compactions:       nativeStore{ctx, b, "compact"},
		BackupKey:         nativeStore{ctx, b, "backup"},
		PhoneSSH:          true,
		ExportFile:        b.exporter(ctx),
		Recorder:          b.recorder(ctx),
		TavernPicker:      b.pickTavern,
		PreferencesPicker: b.pickPreferences,
		StoragePath: func() string {
			if base := b.filesDir.Load(); base != nil && ctx.Err() == nil {
				return *base
			}
			return ""
		},
	})
	if err := b.bindings.Add(application.NewService(b.service)); err != nil {
		retire()
		return nil, err
	}
	return b, nil
}

func permitted(name string, args []json.RawMessage) bool {
	switch name {
	case "ChatAlertPermission":
		return len(args) == 1 && (string(args[0]) == "true" || string(args[0]) == "false")
	case "SyncChatAlerts":
		return len(args) == 4
	case "ResolveChatAlert", "CloseChatBanner":
		return len(args) == 2
	case "TakeChatAlertClick", "PendingReplay":
		return len(args) == 0
	case "ResolveReplay":
		return len(args) == 2
	case "Watch":
		return len(args) == 3
	case "SpeechCreate":
		return len(args) == 2
	case "SpeechSend":
		return len(args) == 5
	case "Unwatch", "ReadComputerSettings", "WatchPair", "ReconnectPair":
		return len(args) == 1
	case "SaveComputerSettings":
		return len(args) == 6
	case "PreviewLegacyComputers", "PreviewSSHProfiles":
		return len(args) == 0
	case "ConnectLegacyPair":
		return len(args) == 5
	case "CloudState", "CloudHosts", "CloudUploadTarget":
		return len(args) == 0
	case "CloudProviders", "CloudAwaitQR", "CloudRefresh", "CloudLogout", "CloudPollPairing",
		"CloudCancelPairing", "WatchCloud", "ReconnectCloud", "Backup":
		return len(args) == 1
	case "CloudForgetHost", "CloudRemoveHost", "CloudClaimPairing", "ConnectCloud":
		return len(args) == 2
	case "CloudStartQR", "CloudResolvePairing", "CloudUpload", "Compaction":
		return len(args) == 3
	case "CloudLogin":
		return len(args) == 4
	case "TavernPreviewMigration":
		return len(args) == 1 && string(args[0]) == "true"
	case "Agent":
		// The same Wails method also controls the desktop Agent Host. Only
		// pairedAgent's session-scoped routes may reach it from ArkWeb.
		var route string
		return len(args) == 2 && json.Unmarshal(args[0], &route) == nil && (route == "paired" || route == "paired-info")
	case "ReadPullRequest":
		return len(args) == 2
	case "CanDelete":
		return len(args) == 1
	case "Delete":
		return len(args) == 2
	case "HasMobileEngine", "MobileEngine", "ConnectMobile",
		"ConnectPair", "ConnectSaved", "SavedComputers", "ForgetComputer",
		"ConnectSSH", "SSHProfiles", "PendingSSHKey", "SaveSSHProfile", "ForgetSSHProfile",
		"Connect", "Disconnect", "Sessions", "SearchSessions", "Create", "CreateWithPreset", "CreateNewChat", "ApplyChatOption",
		"Rename", "ArchiveSessions", "UnarchiveSession", "SetSessionsPinned", "Fork", "ForkPrompt", "ReplyVersions",
		"ContinueConversation", "TimelineEdit", "TimelineNotify", "PreviewAttachment",
		"PromptConnection", "StagePromptFile", "DiscardPromptFile", "SendWithFiles", "SendDuringTurn", "References",
		"Commands", "ExecuteCommand", "LoadDrafts", "SaveDrafts", "SaveLastSession", "LoadSessionSeen", "SaveSessionSeen",
		"LoadWorkspaceSelection", "SaveWorkspaceSelection", "LoadSessionFolders", "SaveSessionFolders", "SessionCreatedAt",
		"PreviewLegacySessionFolders", "ApplyLegacySessionFolders", "PreviewLegacyDraft",
		"PreviewLegacyReplyVersions", "ApplyLegacyReplyVersions",
		"PreviewLegacyWorkspaceOrganization", "ApplyLegacyWorkspaceOrganization",
		"PreviewLegacyUnread", "ApplyLegacyUnread",
		"ReadAgentPresets", "SetDefaultAgentPreset", "ReadAgentPreset",
		"ReadPresetTemplate", "BuildPresetFiles",
		"SessionInbox", "UpdateInbox", "History", "Send", "Respond", "Cancel", "CancelTurn", "WatchAutoResume",
		"UnwatchAutoResume", "DecideAutoResume", "Tool", "Subscribe", "Unsubscribe", "PreviewImage",
		"PreviewArtifact", "DownloadArtifact",
		"ReadRuntimeSettings", "EditRuntimeSetting",
		"ReadSubagentModels", "EditSubagentModels",
		"MCPSettings", "CreateMCPServer", "SetMCPServerEnabled", "RemoveMCPServer", "ProbeMCPServer", "RestartMCPServer",
		"ReadHostPlugins", "SetHostPlugin", "PreviewPluginArchive",
		"ReadNativePanels", "ReadNativePanel", "InvokeNativePanelCopy",
		"ReadSessionPanels", "ReadSessionPanel",
		"CordisInventory", "StopCordisPlugin", "RemoveCordisPlugin",
		"Providers", "CreateProvider", "DiscoverProvider", "SetProviderKey", "RemoveProviderKey", "RemoveProvider",
		"ReadPermissionDefaults", "SetPermissionDefault",
		"SpeechCatalog", "SpeechFollow", "SpeechPrepare", "SpeechCancelPreparation", "SpeechConfigure",
		"SpeechRecording", "SpeechTranscribeRecording", "SpeechTranscribe", "SpeechVoices", "SpeechSynthesize",
		"Companion", "ExportCompanion",
		"TavernShelf", "TavernRecent", "TavernImportCard", "TavernCreateCard", "TavernUpdateCard", "TavernExportCard",
		"TavernCardDrafts", "TavernOpenCardDraft", "TavernSaveCardDraft", "TavernRebaseCardDraft", "TavernApplyCardDraft", "TavernDeleteCardDraft",
		"TavernPreviewDeepSeek", "TavernDiscardDeepSeek", "TavernImportDeepSeek",
		"TavernPathUsage", "TavernTree", "TavernSetHidden", "TavernDeleteChat", "TavernDeleteCharacter",
		"TavernDeleteMessage", "TavernDeleteFrom", "TavernUndoDeleteFrom",
		"TavernSendOnly", "TavernNarrate", "TavernContinueReply", "TavernImpersonate",
		"TavernSavePersona", "TavernDeletePersona", "TavernSetDefaultPersona", "TavernPersonas",
		"TavernRemember", "TavernSetRemember", "TavernDecideRemember",
		"TavernRolls", "TavernSetRolls",
		"TavernDirector", "TavernSetDirector", "TavernSetDirectorMemory", "TavernSetDirectorPackPrompts", "TavernSetDirectorPackStateEvents", "TavernRunDirector",
		"TavernLegacyEventPrompts", "TavernAdoptLegacyEventPrompts",
		"TavernNewGroup", "TavernSetGroup", "TavernGroupSend", "TavernGroupSendWithListener", "TavernGroupRegenerate",
		"TavernNewChat", "TavernImportChat", "TavernChat", "TavernSearch", "TavernExportChat", "TavernSend",
		"TavernChange", "TavernRegenerate", "TavernConfirmMigration", "TavernConfirmMigrationBindings",
		"TavernConfirmMigrationWithHistory", "TavernBooks", "TavernUseBook",
		"TavernImportBook", "TavernExportBook", "TavernPrompts", "TavernSetPrompts", "TavernImportPreset",
		"TavernPacks", "TavernImportPack", "TavernExportPack", "TavernExportPackResource", "TavernRemovePack",
		"TavernBookAuthorDrafts", "TavernSaveAuthorBook", "TavernSaveAuthorCard", "TavernSaveCardAuthorBook",
		"TavernPackCardSources", "TavernPreviewPackCard", "TavernExportPackCard",
		"TavernPackDraftSources", "TavernPackDraftMedia", "TavernPackAuthorDrafts", "TavernPreviewPackDraft", "TavernExportPackDraft",
		"TavernImportPackCast", "TavernImportPackMember", "TavernReadPackCast",
		"TavernBindings", "TavernPreviewBindings", "TavernSetBindings",
		"TavernGlobalScripts", "TavernImportGlobalScripts", "TavernExportGlobalScripts",
		"TavernSetGlobalScriptEnabled", "TavernSetGlobalScriptOrder", "TavernDeleteGlobalScript",
		"TavernChatScripts", "TavernRunScript", "TavernRunReplyScript", "TavernRunSentScript",
		"TavernStartScriptPanel", "TavernPressScriptPanel", "TavernCloseScriptPanel",
		"TavernListenScript", "TavernListenScripts", "TavernCooperateScripts", "TavernShareScriptEvents", "TavernCloseScriptListener",
		"TavernState", "TavernSetStateValue", "TavernSetStateEnabled", "TavernAgentRuns",
		"SaveConversation", "SaveReplay", "DownloadFile", "ExportSession",
		"TerminalInput", "TeamBoard", "TeamInbox", "SetTeamEnabled", "DecodeReplay",
		"PreviewProfile", "ApplyProfile", "ReadProfileExport", "ProfileCode", "SaveProfile":
		return true
	}
	return false
}

func (b *bridge) deliver(value any) {
	data, err := json.Marshal(value)
	if err != nil {
		if reply, ok := value.(response); ok {
			data, _ = json.Marshal(response{ID: reply.ID, Error: "ohos/encoding"})
		} else {
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.emit != nil {
		b.emit(data)
	}
}

func (b *bridge) send(raw []byte) bool {
	var r request
	if json.Unmarshal(raw, &r) != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.emit == nil {
		return false
	}
	if r.Cancel != "" {
		if cancel := b.pending[r.Cancel]; cancel != nil {
			cancel()
		}
		return true
	}
	if r.ID == "" || b.pending[r.ID] != nil {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.pending[r.ID] = cancel
	b.calls.Go(func() {
		defer cancel()
		reply := b.invoke(ctx, r)
		b.mu.Lock()
		delete(b.pending, r.ID)
		b.mu.Unlock()
		if ctx.Err() == nil {
			b.deliver(reply)
		}
	})
	return true
}

func (b *bridge) invoke(ctx context.Context, r request) response {
	reply := response{ID: r.ID}
	method := b.bindings.GetByID(r.Method)
	if method == nil || !permitted(method.Name, r.Args) {
		reply.Error = "ohos/unsupported"
		return reply
	}
	if method.Name == "PendingReplay" || method.Name == "ResolveReplay" {
		reply.Result, reply.Error = b.textShare(ctx, r.Args)
		return reply
	}
	isTavern := strings.HasPrefix(method.Name, "Tavern")
	if (isTavern || method.Name == "Backup") && !b.prepareStorage(ctx) {
		reply.Error = "backup/storage"
		if isTavern {
			reply.Error = "tavern/storage"
		}
		return reply
	}
	value, err := method.Call(ctx, r.Args)
	if err != nil {
		// Never pass the argument payload or Wails' serialized cause into ArkTS.
		var call *application.CallError
		if errors.As(err, &call) && call.Kind == application.RuntimeError {
			reply.Error = call.Message
			if isTavern {
				reply.Error = tavernError(reply.Error)
			}
		} else {
			reply.Error = "ohos/invalid-arguments"
		}
		return reply
	}
	if method.Name == "Companion" {
		if reply.Error = b.companionWidget(ctx, r.Args, value); reply.Error != "" {
			return reply
		}
	}
	reply.Result = value
	return reply
}

func (b *bridge) close() {
	b.mu.Lock()
	b.emit = nil
	b.native = nil
	b.retire()
	for _, cancel := range b.pending {
		cancel()
	}
	b.mu.Unlock()
	// Native teardown must not wait on network operations. No more callbacks
	// may enter the view after the function pointer is released.
	go func() {
		b.calls.Wait()
		b.service.ServiceShutdown()
	}()
}

func main() {}
