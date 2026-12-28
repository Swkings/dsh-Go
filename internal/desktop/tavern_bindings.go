package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernBindings(target tavern.PackTarget) (tavern.PackScopeView, error) {
	return s.tavern.Bindings(target)
}

func (s *Service) TavernPreviewBindings(target tavern.PackTarget, expected tavern.PackRevision, edits []tavern.PackEdit) (tavern.PackScopeView, error) {
	return s.tavern.PreviewBindings(target, expected, edits)
}

func (s *Service) TavernSetBindings(target tavern.PackTarget, expected tavern.PackRevision, operationID string, edits []tavern.PackEdit) (tavern.PackChange, error) {
	return s.tavern.SetBindings(target, expected, operationID, edits)
}
