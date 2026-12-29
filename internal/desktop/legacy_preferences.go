package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Only an authenticated, remembered pairing has the same public key hash
// on both clients. Names, addresses and a Relay ID cannot identify a Host.
func legacyHostSuffix(owner string) string {
	switch owner {
	case "local":
		return ".computer.this"
	case "mobile":
		return ".local.local"
	}
	if id, ok := strings.CutPrefix(owner, "pair:"); ok && id != "" {
		return ".computer." + id
	}
	return ""
}

func legacyHostPreference(owner, prefix string) string {
	if suffix := legacyHostSuffix(owner); suffix != "" {
		return prefix + suffix
	}
	return ""
}

// Only decode the selected preference, including the JSON string stored in
// SharedPreferences on desktop and the Android XML representation.
func preferenceValue(data []byte, key string, invalid error) ([]byte, error) {
	data = bytes.TrimSpace(data)
	if bytes.HasPrefix(data, []byte("<")) {
		var prefs struct {
			Items []struct {
				Name string `xml:"name,attr"`
				JSON string `xml:",chardata"`
			} `xml:"string"`
		}
		if xml.Unmarshal(data, &prefs) != nil {
			return nil, invalid
		}
		data = nil
		for _, item := range prefs.Items {
			if item.Name == "flutter."+key || item.Name == key {
				data = []byte(item.JSON)
				break
			}
		}
	} else if bytes.HasPrefix(data, []byte("{")) {
		var prefs map[string]json.RawMessage
		if json.Unmarshal(data, &prefs) != nil {
			return nil, invalid
		}
		data = prefs["flutter."+key]
		if data == nil {
			data = prefs[key]
		}
		var raw string
		if json.Unmarshal(data, &raw) == nil {
			data = []byte(raw)
		}
	}
	return data, nil
}

func preferenceRows(data []byte, key string, invalid error) ([]json.RawMessage, error) {
	value, err := preferenceValue(data, key, invalid)
	var rows []json.RawMessage
	if err != nil || json.Unmarshal(value, &rows) != nil || rows == nil {
		return nil, invalid
	}
	return rows, nil
}

func (s *Service) pickPreferences(ctx context.Context, invalid error) ([]byte, error) {
	if s.readPrefs != nil {
		return s.readPrefs(ctx)
	}
	return openPreferences(invalid)
}

func openPreferences(invalid error) ([]byte, error) {
	path, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).
		AddFilter("JSON / XML", "*.json;*.xml").PromptForSingleSelection()
	if err != nil {
		return nil, errors.New("share/dialog")
	}
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if mobilePlatform {
		// Wails imports a private copy for mobile file selections. Preferences
		// can contain unrelated personal data, so release the copy immediately.
		if os.Remove(path) != nil {
			return nil, errors.New("preferences/import-cleanup")
		}
	}
	if err != nil {
		return nil, invalid
	}
	return data, nil
}
