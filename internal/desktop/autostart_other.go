//go:build android || ios || (!windows && !linux && !darwin)

package desktop

func desktopLoginItem(_ *bool) (LoginItem, error) {
	return LoginItem{}, nil
}
