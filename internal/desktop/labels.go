package desktop

// NativeLabels keeps file filters and tray items in the same language as
// the WebView. File extensions, destinations and actions remain native.
type NativeLabels struct {
	Open            string `json:"open"`
	Pair            string `json:"pair"`
	Quit            string `json:"quit"`
	Archive         string `json:"archive"`
	Text            string `json:"text"`
	Replay          string `json:"replay"`
	WorkspaceUpload string `json:"workspaceUpload"`
	TavernBackup    string `json:"tavernBackup"`
	TavernPreset    string `json:"tavernPreset"`
	TavernScript    string `json:"tavernScript"`
	TavernPack      string `json:"tavernPack"`
	Book            string `json:"book"`
	Card            string `json:"card"`
	Chat            string `json:"chat"`
	ImportPack      string `json:"importPack"`
	ExportPack      string `json:"exportPack"`
}

func (s *Service) SetNativeLabels(labels NativeLabels) {
	s.mu.Lock()
	s.labels = labels
	s.mu.Unlock()
	if s.UpdateTray != nil {
		s.UpdateTray(labels)
	}
}

func (s *Service) native() NativeLabels {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.labels
}
