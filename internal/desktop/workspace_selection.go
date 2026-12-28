package desktop

type WorkspaceSelection struct {
	Scope       string `json:"scope"`
	WorkspaceID string `json:"workspaceId"`
}

func (s *Service) LoadWorkspaceSelection() (WorkspaceSelection, error) {
	target := s.draftTarget()
	if target.key == "" {
		return WorkspaceSelection{}, nil
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	record, err := s.drafts.read()
	if err != nil {
		return WorkspaceSelection{}, err
	}
	if target != s.draftTarget() {
		return WorkspaceSelection{}, errDisconnected
	}
	return WorkspaceSelection{Scope: target.key, WorkspaceID: record.Workspace[target.owner]}, nil
}

// Selecting all conversations forgets only this Host's workspace.
func (s *Service) SaveWorkspaceSelection(update WorkspaceSelection) error {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	target := s.draftTarget()
	if update.Scope == "" || update.Scope != target.key {
		return errDisconnected
	}
	record, err := s.drafts.read()
	if err != nil {
		return err
	}
	if target != s.draftTarget() {
		return errDisconnected
	}
	if record.Workspace[target.owner] == update.WorkspaceID {
		return nil
	}
	if update.WorkspaceID == "" {
		delete(record.Workspace, target.owner)
	} else {
		if record.Workspace == nil {
			record.Workspace = make(map[string]string)
		}
		record.Workspace[target.owner] = update.WorkspaceID
	}
	return s.drafts.write(record)
}
