package tavern

import (
	"crypto/sha256"
	"errors"
	"fmt"
)

type RollEntry struct {
	Source   int    `json:"source"`
	Status   string `json:"status"`
	Code     string `json:"code"`
	Dice     string `json:"dice"`
	Label    string `json:"label"`
	Values   []int  `json:"values"`
	Modifier int    `json:"modifier"`
	Total    int    `json:"total"`
	Target   *int   `json:"target"`
	Pass     *bool  `json:"pass"`
}

type RollPanel struct {
	Enabled             bool        `json:"enabled"`
	Protected           bool        `json:"protected"`
	ReceiptsUnavailable bool        `json:"receiptsUnavailable"`
	Revision            string      `json:"revision"`
	Receipts            []RollEntry `json:"receipts"`
}

var errRollStale = errors.New("tavern/roll-stale")

func (t tree) rollRevision(card, id string) string {
	h := t[0]
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{card, id, h.Revision, t.leaf(), h.RollEnabled, h.RollRevision})))
}

func (l *Library) Rolls(cardID, id string) (RollPanel, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return RollPanel{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return RollPanel{}, errShelfStorage
	}
	out := RollPanel{Enabled: t[0].RollEnabled, Protected: t.protectedBranch(t.leaf()), Revision: t.rollRevision(cardID, id), Receipts: []RollEntry{}}
	if !out.Enabled || out.Protected {
		return out, nil
	}
	rows, err := t.branchRolls(path)
	if err != nil {
		// A damaged ledger cannot take away the user's right to revoke.
		out.ReceiptsUnavailable = true
		return out, nil
	}
	for i := t[0].Next; i != 0; i = t[i].Next {
		for _, r := range rows[i] {
			item := RollEntry{Source: i, Status: r.Status, Values: []int{}}
			switch r.Status {
			case "committed":
				result := r.Result
				item.Dice, item.Values, item.Modifier = result.Dice, result.Values, result.Modifier
				item.Total, item.Target, item.Pass = result.Total, result.Target, result.Pass
				if result.Label != nil {
					item.Label = *result.Label
				}
			case "rejected":
				code, _ := r.Error["code"].(string)
				if code != "invalid_argument" && code != "invalid_arguments" {
					continue
				}
				item.Code = code
			default:
				continue
			}
			out.Receipts = append(out.Receipts, item)
		}
	}
	return out, nil
}

func (l *Library) SetRolls(cardID, id string, enabled bool, expectedRevision string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return errShelfBusy
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return err
	}
	t, err := readTree(path)
	if err != nil {
		return errShelfStorage
	}
	if expectedRevision != t.rollRevision(cardID, id) {
		return errRollStale
	}
	if enabled {
		if t.protectedBranch(t.leaf()) {
			return errRollUnavailable
		}
		if _, err := t.rollLedger(path); err != nil {
			return err
		}
	}
	t[0].RollEnabled = enabled
	t[0].RollRevision++
	if save(path+".tree", encoded(t)) != nil {
		return errShelfStorage
	}
	return nil
}
