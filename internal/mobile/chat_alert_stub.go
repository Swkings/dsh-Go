//go:build (!android && !ios) || !cgo

package mobile

func OnChatAlertClick(func(string)) {}

func chatAlertCommand(string, string, bool) (string, error) {
	return "unsupported", nil
}
