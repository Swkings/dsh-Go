package desktop

import (
	"errors"
	"os"
	"runtime"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const mobilePlatform = runtime.GOOS == "android" || runtime.GOOS == "ios"

// SaveConversation takes only the reviewed text. Only the native dialog can
// choose a destination, so a page cannot supply a path on the local computer.
func (s *Service) SaveConversation(text string) (bool, error) {
	if mobilePlatform {
		return mobile.SaveDocument("DSH Go.txt", []byte(text))
	}
	app := application.Get()
	path, err := app.Dialog.SaveFile().
		SetFilename("DSH Go.txt").
		AddFilter(s.native().Text, "*.txt").
		AttachToWindow(app.Window.Current()).
		PromptForSingleSelection()
	if err != nil {
		return false, errors.New("export/dialog-failed")
	}
	if path == "" {
		return false, nil
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		return false, errors.New("export/write-failed")
	}
	return true, nil
}
