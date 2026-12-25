package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernTree(cardID, id string) ([]tavern.TreeNode, error) {
	return s.tavern.Tree(cardID, id)
}

func (s *Service) TavernSetHidden(cardID, id string, target int, hidden bool) (tavern.Chat, error) {
	return s.tavern.SetHidden(cardID, id, target, hidden)
}
