package desktop

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Swkings/dsh-Go/internal/gateway"
)

var invalidComputers = errors.New("gateway/invalid-computers-file")

func legacyComputers(data []byte) ([]gateway.ComputerHint, error) {
	rows, err := preferenceRows(data, "paired_computers", invalidComputers)
	if err != nil {
		return nil, err
	}
	out := make([]gateway.ComputerHint, 0, len(rows))
	seen := make(map[string]bool)
	for _, raw := range rows {
		var entry struct{ Name, Key string }
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		fp := gateway.ComputerFingerprint(entry.Key)
		if fp == "" || seen[fp] {
			continue
		}
		seen[fp] = true
		out = append(out, gateway.ComputerHint{Name: entry.Name, Fingerprint: fp})
	}
	if len(out) == 0 && len(rows) > 0 {
		return nil, invalidComputers
	}
	return out, nil
}

func (s *Service) PreviewLegacyComputers(ctx context.Context) ([]gateway.ComputerHint, error) {
	data, err := s.pickPreferences(ctx, invalidComputers)
	if err != nil || data == nil {
		return nil, err
	}
	return legacyComputers(data)
}

func (s *Service) ConnectLegacyPair(ctx context.Context, link, name, relayToken string, remember bool, fingerprint string) (PairConnection, error) {
	if err := gateway.CheckPairLink(link, fingerprint); err != nil {
		return PairConnection{}, err
	}
	return s.ConnectPair(ctx, link, name, relayToken, remember)
}
