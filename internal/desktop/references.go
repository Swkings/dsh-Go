package desktop

import (
	"cmp"
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type Reference struct {
	Path          string `json:"path,omitempty"`
	Directory     bool   `json:"directory,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	Title         string `json:"title,omitempty"`
	Cwd           string `json:"cwd,omitempty"`
	Mention       string `json:"mention,omitempty"`
	SameWorkspace bool   `json:"sameWorkspace,omitempty"`
}

// A draft's @ query belongs only to the chat snapshot in which it was typed.
func (s *Service) References(ctx context.Context, id, scope, kind, query string) ([]Reference, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return nil, errDisconnected
	}
	var method string
	switch kind {
	case "file":
		method = "fileReferences/list"
	case "session":
		method = "sessionReferenceResolver/candidates"
	default:
		return nil, errors.New("dsh/unsupported-operation")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	if target.ctx.Err() != nil {
		return nil, errDisconnected
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, err := c.Call(ctx, method, map[string]any{"agentId": id, "query": query})
	refs := referenceRows(value, kind, id)
	if target.ctx.Err() != nil {
		return nil, errDisconnected
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if dsh.EndpointAbsent(err, method) {
		return nil, errors.New("dsh/unsupported-operation")
	}
	if err != nil {
		return nil, publicFailure(err)
	}
	return refs, nil
}

func referenceRows(value any, kind, id string) []Reference {
	rows, _ := value.([]any)
	refs := make([]Reference, 0, len(rows))
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if kind == "file" {
			if path, _ := row["path"].(string); path != "" {
				refs = append(refs, Reference{Path: path, Directory: row["kind"] == "directory"})
			}
			continue
		}
		session, _ := row["sessionId"].(string)
		mention, _ := row["mention"].(string)
		if session == "" || session == id || mention == "" {
			continue
		}
		title, _ := row["displayTitle"].(string)
		label, _ := row["label"].(string)
		cwd, _ := row["cwd"].(string)
		refs = append(refs, Reference{SessionID: session, Title: cmp.Or(title, label, session),
			Cwd: cwd, Mention: mention, SameWorkspace: row["sameWorkspace"] == true})
	}
	return refs
}
