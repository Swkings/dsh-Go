package desktop

import "testing"

func TestTavernLegacyEventQueueUnavailable(t *testing.T) {
	dir := t.TempDir()
	s := &Service{}
	s.tavern.StoragePath = func() string { return dir }
	t.Cleanup(s.tavern.Close)
	card, err := s.TavernCreateCard("Guide", "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.TavernNewChat(card.ID, "Player")
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range []bool{true, false} {
		if read {
			_, err = s.TavernLegacyEventPrompts(card.ID, chat.ID)
		} else {
			_, err = s.TavernAdoptLegacyEventPrompts(card.ID, chat.ID, "unreviewed")
		}
		if err == nil || err.Error() != "tavern/director-pack-prompts-unavailable" {
			t.Fatal("unavailable queue", err)
		}
	}
	state, err := s.TavernDirector(card.ID, chat.ID)
	if err != nil || state.Enabled || state.LegacyEventPrompts != 0 || state.PackPromptsEnabled || state.PackStateEventsEnabled {
		t.Fatal("failed request changed authority", err)
	}
}
