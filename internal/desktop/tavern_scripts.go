package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/tavern"
)

func (s *Service) TavernGlobalScripts() ([]tavern.ScriptEntry, error) {
	return s.tavern.GlobalScripts()
}

func (s *Service) TavernImportGlobalScripts(ctx context.Context) (bool, error) {
	name, raw, err := s.imports.read(ctx, "script", s.native().TavernScript, "*.json")
	if err != nil || name == "" {
		return false, err
	}
	_, err = s.tavern.ImportGlobalScripts(raw)
	return err == nil, err
}

func (s *Service) TavernExportGlobalScripts(id string) (bool, error) {
	raw, err := s.tavern.ExportGlobalScripts(id)
	if err != nil {
		return false, err
	}
	return s.saveTavernFile(raw, "scripts", "json")
}

func (s *Service) TavernSetGlobalScriptEnabled(id string, enabled bool) error {
	_, err := s.tavern.SetGlobalScriptEnabled(id, enabled)
	return err
}

func (s *Service) TavernSetGlobalScriptOrder(folderID string, ids []string) error {
	return s.tavern.SetGlobalScriptOrder(folderID, ids)
}

func (s *Service) TavernDeleteGlobalScript(id string) error {
	return s.tavern.DeleteGlobalScript(id)
}

func (s *Service) TavernChatScripts(cardID, id string) (tavern.ScriptCatalog, error) {
	return s.tavern.ChatScripts(cardID, id, "")
}

func (s *Service) TavernRunScript(ctx context.Context, cardID, id, digest, button string) (tavern.ScriptResult, error) {
	return s.tavern.RunScript(ctx, cardID, id, digest, button)
}

func (s *Service) TavernRunReplyScript(ctx context.Context, cardID, id, digest, receipt string) (tavern.ScriptResult, error) {
	return s.tavern.RunReplyScript(ctx, cardID, id, digest, receipt)
}

func (s *Service) TavernRunSentScript(ctx context.Context, cardID, id, digest, receipt string) (tavern.ScriptResult, error) {
	return s.tavern.RunSentScript(ctx, cardID, id, digest, receipt)
}

func (s *Service) TavernStartScriptPanel(ctx context.Context, cardID, id, digest, panelID string) (tavern.ScriptPanel, error) {
	return s.tavern.StartScriptPanel(ctx, cardID, id, digest, panelID)
}

func (s *Service) TavernPressScriptPanel(ctx context.Context, panelID, receipt, button string) (tavern.ScriptPanel, error) {
	return s.tavern.PressScriptPanel(ctx, panelID, receipt, button)
}

func (s *Service) TavernCloseScriptPanel(panelID string) error {
	return s.tavern.CloseScriptPanel(panelID)
}

func (s *Service) TavernListenScript(ctx context.Context, cardID, id, digest, listenerID, reply, sent string, resume bool) (tavern.ScriptListenerResult, error) {
	return s.tavern.ListenScript(ctx, cardID, id, digest, listenerID, reply, sent, resume)
}

func (s *Service) TavernListenScripts(ctx context.Context, cardID, id string, digests []string, listenerID, reply, sent string, resume bool) (tavern.ScriptListenersResult, error) {
	return s.tavern.ListenScripts(ctx, cardID, id, digests, listenerID, reply, sent, resume)
}

func (s *Service) TavernCooperateScripts(ctx context.Context, cardID, id string, digests []string, listenerID, reply, sent string) (tavern.ScriptListenersResult, error) {
	return s.tavern.CooperateScripts(ctx, cardID, id, digests, listenerID, reply, sent)
}

func (s *Service) TavernShareScriptEvents(ctx context.Context, cardID, id string, digests []string, listenerID, reply, sent string) (tavern.ScriptListenersResult, error) {
	return s.tavern.ShareScriptEvents(ctx, cardID, id, digests, listenerID, reply, sent)
}

func (s *Service) TavernCloseScriptListener(listenerID string) error {
	return s.tavern.CloseScriptListener(listenerID)
}
