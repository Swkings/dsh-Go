// Package desktop owns the connections used by the Wails window.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/forum"
	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/host"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/account"
	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/Swkings/dsh-Go/internal/social"
	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/Swkings/dsh-Go/internal/workshop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type Service struct {
	UpdateTray func(NativeLabels)
	labels     NativeLabels
	emit       func(string, any)
	engine     mobile.Driver
	exportFile mobile.Exporter
	openDoc    mobile.DocumentOpener
	recorder   Recorder
	voice      speechCall
	widget     func(mobile.WidgetState) bool
	alerts     *chatAlerts
	switchMu   sync.Mutex
	mu         sync.Mutex
	client     *dsh.Client
	drafts     drafts
	draftScope draftScope
	versions   *replySession
	created    *sessionCreatedCache
	folderPlan *pendingFolderImport
	layoutPlan *pendingWorkspaceImport
	unreadPlan *pendingUnread
	readPrefs  func(context.Context) ([]byte, error)
	tunnel     io.Closer
	identity   gateway.Identity
	computers  vault.Store
	sshStore   vault.Store
	phoneSSH   bool
	pendingSSH SSHProfile
	paired     *pairedHost
	streams    map[string]*stream

	cloud                account.Account
	cloudSession         *remote.Session
	compaction           compactions
	backupKey            vault.Store
	storagePath          func() string
	connectionGeneration uint64
	promptFiles          map[string]*pendingFile
	profile              *pendingProfile
	replay               mobile.ReplayPage
	openedProfile        *openedProfile
	sharedAttachments    *mobile.OpenedFile
	sharedFiles          map[string]*sharedDraftFile
	workshop             workshop.Library
	pulls                pullState
	overlayMu            sync.Mutex
	petAsks              petAskState
	unbindPet            func()
	hosted               share.Hosted
	forum                forum.Account
	porch                social.Porch

	localMu sync.Mutex
	local   *host.Client
	channel *host.Channel
	tavern  tavern.Library
	imports tavernImports
	models  modelRoom
	light   companionLight
	notes   foregroundNotes
}

// ArkWeb uses Go's Linux ABI, but must never consult desktop SSH files or
// the desktop keyring. The host sets these once when creating a document.
type Platform struct {
	Drafts, Computers, SSH vault.Store
	CloudAccount           vault.Store
	Compactions            vault.Store
	BackupKey              vault.Store
	CompanionLight         vault.Store
	ForegroundNotes        vault.Store
	PhoneSSH               bool
	ExportFile             mobile.Exporter
	Recorder               Recorder
	StoragePath            func() string
	TavernPicker           TavernPicker
	PreferencesPicker      func(context.Context) ([]byte, error)
	ChatAlerts             mobile.AlertCommand
	AlertClicks            func(func(string))
}

func New(emit func(string, any)) *Service {
	s := NewWithPlatform(emit, nil, Platform{
		Drafts:          vault.Record("chat-drafts-v1"),
		CompanionLight:  vault.Record("companion-light-v1"),
		ForegroundNotes: vault.Record("companion-notes-v1"),
		Computers:       vault.Record("computers-v1"),
		SSH:             vault.Record("ssh-profiles-v1"),
		Compactions:     vault.Record("chat-compactions-v1"),
		BackupKey:       vault.Record("remote.session_backup.v1.key"),
		PhoneSSH:        mobilePlatform,
		Recorder:        mobile.SpeechRecorder(),
	})
	s.pulls.account = workshop.NewPullAccount(vault.Record("github-pulls-v1"))
	return s
}

func NewWithPlatform(emit func(string, any), engine mobile.Driver, platform Platform) *Service {
	if mobilePlatform {
		platform.StoragePath = application.Mobile.StoragePath
	}
	s := &Service{
		emit:        emit,
		engine:      engine,
		exportFile:  platform.ExportFile,
		openDoc:     mobile.DocumentViewer(),
		recorder:    platform.Recorder,
		widget:      mobile.WidgetUpdater(),
		tavern:      tavern.Library{StoragePath: platform.StoragePath},
		imports:     tavernImports{pick: platform.TavernPicker},
		readPrefs:   platform.PreferencesPicker,
		porch:       newPorch(),
		drafts:      drafts{store: platform.Drafts},
		light:       companionLight{store: platform.CompanionLight},
		notes:       foregroundNotes{store: platform.ForegroundNotes},
		cloud:       account.Account{Store: platform.CloudAccount},
		compaction:  compactions{store: platform.Compactions},
		backupKey:   platform.BackupKey,
		storagePath: platform.StoragePath,
		computers:   platform.Computers,
		sshStore:    platform.SSH,
		phoneSSH:    platform.PhoneSSH,
		streams:     make(map[string]*stream),
	}
	s.replay.OnUnload = s.unloadSharePage
	s.voice.post, s.voice.unbind = mobile.BindVoiceCall(s.onVoiceEvent)
	if runtime.GOOS == "android" {
		s.unbindPet = mobile.BindPetAsk(s.petAsk)
	}
	if mobilePlatform {
		s.alerts = newChatAlerts(emit)
		s.exportFile = mobile.ExportFile
	} else if cmd := platform.ChatAlerts; cmd != nil {
		s.alerts = &chatAlerts{
			emit: emit, post: cmd.Post, dismiss: cmd.Dismiss, clearAll: cmd.Clear,
			permission: func(request bool) (string, error) { return cmd("permission", "", request) },
			listen:     platform.AlertClicks,
			live:       cmd.Activity,
		}
		platform.AlertClicks(s.alerts.clicked)
	}
	return s
}

func launchURL(line string) (*url.URL, string, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "dsh web:"))
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Query().Get("token") == "" {
		return nil, "", errors.New("dsh/invalid-login")
	}
	token := u.Query().Get("token")
	u.RawQuery, u.Fragment = "", ""
	return u, token, nil
}

func (s *Service) Connect(ctx context.Context, line string) (string, error) {
	u, token, err := launchURL(line)
	if err != nil {
		return "", err
	}
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	client, err := dsh.Login(ctx, u.String(), token)
	if err != nil {
		return "", err
	}
	s.replace(client, nil, "direct:"+u.String())
	return u.Host, nil
}

func (s *Service) ConnectLocal(ctx context.Context) (string, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	state, err := s.Engine(ctx, "start")
	if err != nil {
		return "", err
	}
	if !state.Running {
		return "", errors.New("dsh/not-running")
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", state.Port)
	client, err := dsh.Login(ctx, base, state.Token)
	if err != nil {
		return "", err
	}
	s.replace(client, nil, "local")
	return "本机 DSH", nil
}

type connectionChange uint8

const (
	switchHost connectionChange = iota
	resumeHost
	shutdownHost
)

// Only replace a working connection after authentication of the next one.
func (s *Service) replace(next *dsh.Client, tunnel io.Closer, owner string) {
	s.replaceConnection(next, tunnel, owner, switchHost)
}

func (s *Service) replaceConnection(next *dsh.Client, tunnel io.Closer, owner string, change connectionChange) {
	s.mu.Lock()
	if s.alerts != nil && (s.client != nil || next == nil) {
		s.alerts.stop()
	}
	if change != shutdownHost && (runtime.GOOS == "ios" || runtime.GOOS == "android") {
		mobile.PublishShortcuts([]mobile.HomeShortcut{})
	}
	s.petAsks.active = nil
	s.petAsks.computer = nil
	s.petAsks.clearPreview()
	if cancel := s.petAsks.cancel; cancel != nil {
		cancel()
	}
	for key, st := range s.streams {
		st.cancel()
		delete(s.streams, key)
	}
	old, previous, agents := s.client, s.tunnel, s.paired
	keepDocuments := change == resumeHost && owner != "" && owner == s.draftScope.owner
	mobile.DiscardRecording()
	s.voice.stop()
	mobile.StopSystemSpeech()
	mobile.StopDictation()
	s.client, s.tunnel = next, tunnel
	s.draftScope = newDraftScope(owner)
	s.connectionGeneration++
	s.versions = nil
	s.created = nil
	s.folderPlan = nil
	s.layoutPlan = nil
	s.unreadPlan = nil
	if next != nil {
		s.versions = &replySession{owner: owner, connection: strconv.FormatUint(s.connectionGeneration, 10)}
		s.created = &sessionCreatedCache{batch: make(chan struct{}, 1)}
	}
	clear(s.promptFiles)
	s.discardSharedFilesLocked(func(file *sharedDraftFile) bool {
		return !keepDocuments || file.preview != nil
	})
	s.profile = nil
	s.openedProfile = nil
	attachments := s.sharedAttachments
	s.sharedAttachments = nil
	s.cloudSession, _ = tunnel.(*remote.Session)
	s.paired = nil
	if session, ok := tunnel.(*gateway.Session); ok {
		s.paired = newPairedHost(session)
	} else if session := s.cloudSession; session != nil && (session.Has("agent.backends.v1") || session.Has("dsh.go.agents.v1")) {
		s.paired = cloudHost(session.HostName, next)
	}
	s.mu.Unlock()
	attachments.CloseAttachments()
	if old != nil {
		old.Close()
	}
	if previous != nil {
		previous.Close()
	}
	if agents != nil {
		agents.close()
	}
}

func (s *Service) Disconnect() {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	s.replace(nil, nil, "")
}

var errDisconnected = errors.New("dsh/disconnected")

func (s *Service) clientConnection() (*dsh.Client, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.activeLocked()
	return c, strconv.FormatUint(s.connectionGeneration, 10), err
}

func (s *Service) active() (*dsh.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeLocked()
}

func (s *Service) activeLocked() (*dsh.Client, error) {
	if s.client == nil || s.cloudSession != nil && !s.cloudSession.HasDSH {
		return nil, errDisconnected
	}
	return s.client, nil
}

func (s *Service) ServiceShutdown() error {
	if s.alerts != nil && s.alerts.listen != nil {
		s.alerts.listen(nil)
	}
	s.cloud.Close()
	s.replay.Close()
	s.hosted.Close()
	if s.unbindPet != nil {
		s.unbindPet()
	}
	s.tavern.Close()
	s.imports.close()
	s.models.shutdown()
	// A normal shutdown should leave the last Home Screen items available.
	s.switchMu.Lock()
	s.replaceConnection(nil, nil, "", shutdownHost)
	s.switchMu.Unlock()
	if s.voice.unbind != nil {
		s.voice.unbind()
	}
	s.localMu.Lock()
	defer s.localMu.Unlock()
	s.closeComputerLocked()
	return nil
}
