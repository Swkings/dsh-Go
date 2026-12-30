package dsh

import (
	"context"
	"sort"
)

type alertSummary struct {
	id, parent                            string
	updated                               int64
	running, child, blank, cold, internal bool
	root, hasStatus                       bool
}

func alertSummaryOf(row object) alertSummary {
	updated, _ := integer(row["updatedAt"])
	values := obj(obj(row["projections"])["values"])
	running, hasStatus := row["running"].(bool)
	summary := alertSummary{
		id: str(row["sessionId"]), parent: str(row["parentSessionId"]), updated: updated,
		running: running, hasStatus: hasStatus,
		child: row["origin"] == "subagent", blank: row["blank"] == true,
		internal: row["origin"] == "side" || InternalPreset(str(values["agentPreset"])),
		cold:     row["agentAvailable"] != true && row["projections"] == nil,
	}
	summary.root = !summary.internal && !summary.child && summary.parent == "" && values["subagent"] == nil
	return summary
}

type alertSession struct {
	known, running, awaiting, pending, child, removed bool
	historical, originKnown, internal                 bool
	updated                                           int64
	seen, last, parent                                string
	read                                              *alertRead
}

func (s *alertSession) invalidate() {
	if s.read != nil {
		s.read.cancel()
		s.read = nil
	}
	s.pending = false
}

type alertGeneration struct {
	*alertTracker
	ctx       context.Context
	outcomes  chan alertOutcome
	listed    chan []alertSummary
	dirty     map[string]bool
	periodic  bool
	runs      map[string]chatRun
	lookup    bool
	checkRuns bool
}

func (g *alertGeneration) session(id string) *alertSession {
	s := g.sessions[id]
	if s == nil {
		s = &alertSession{}
		g.sessions[id] = s
	}
	return s
}

func (g *alertGeneration) apply(edge alertEdge) {
	row := edge.row
	if g.runs != nil {
		g.runEdge(edge)
	}
	if g.dirty != nil && edge.kind != "refused" {
		g.dirty[row.id] = true
	}
	s := g.session(row.id)
	switch edge.kind {
	case "added":
		s.removed = false
		s.originKnown, s.internal = true, row.internal
		s.child, s.updated, s.parent = row.child, row.updated, row.parent
	case "removed":
		s.invalidate()
		if s.last != "" {
			g.emit(ChatAlert{Kind: "gone", SessionID: row.id, ID: s.last})
		}
		*s = alertSession{removed: true}
	case "refused":
		if !s.removed && !s.child && !s.internal {
			s.last = "rejected:" + edge.requestID
			g.emit(ChatAlert{Kind: "failed", SessionID: row.id, ID: s.last})
		}
	case "prompt":
		s.awaiting = true
	case "status":
		if s.removed {
			return
		}
		idle := !row.running && (!s.known || s.running || s.awaiting)
		s.known, s.running, s.awaiting = true, row.running, false
		if row.running {
			s.invalidate()
		} else if idle {
			g.probe(row.id, s, false)
		}
	}
}

// Read only the summary fields needed for idle reconciliation. A background
// list must not replace the sidebar's search corpus or subagent routes.
func (g *alertGeneration) refresh() {
	g.dirty = make(map[string]bool)
	go func() {
		raw, err := g.client.Call(g.ctx, "session/list", object{"_request": object{}})
		var rows []alertSummary
		if items, ok := obj(raw)["items"].([]any); err == nil && ok {
			rows = make([]alertSummary, 0, len(items))
			for _, v := range items {
				row := obj(v)
				if _, ok := row["running"].(bool); ok && str(row["sessionId"]) != "" {
					rows = append(rows, alertSummaryOf(row))
				}
			}
		}
		select {
		case g.listed <- rows:
		case <-g.ctx.Done():
		}
	}()
}

func (g *alertGeneration) reconcile(rows []alertSummary) {
	dirty, lookup := g.dirty, g.lookup
	g.dirty, g.lookup = nil, false
	if rows == nil {
		return
	}
	computer := g.client.paired || g.client.tunnel != nil
	var cold []alertSummary
	for _, row := range rows {
		// An extra ancestry lookup must not replay unrelated historical turns.
		if lookup && !dirty[row.id] {
			if run := g.runs[row.id]; run.classified || !run.running {
				continue
			}
		}
		s := g.session(row.id)
		if g.runs != nil {
			g.runSummary(row, dirty[row.id])
		}
		if row.internal {
			s.internal = true
		}
		if lookup || dirty[row.id] {
			// A newer status takes precedence, but carries no ancestry.
			if !s.originKnown && !s.removed {
				s.originKnown, s.child, s.parent = true, row.child, row.parent
				if s.child {
					s.invalidate()
				}
			}
			continue
		}
		if s.removed || g.periodic && (s.running || s.pending || s.read != nil) {
			continue
		}
		missed := s.running || s.pending || s.awaiting || !row.blank && g.seeded && (!s.known || row.updated > s.updated)
		s.known, s.running, s.updated = true, row.running, row.updated
		s.originKnown, s.child, s.parent = true, row.child, row.parent
		s.awaiting = false
		if row.running || row.child {
			s.invalidate()
		} else if missed {
			g.probe(row.id, s, false)
		} else if computer && !row.blank && row.cold {
			if !g.seeded {
				s.historical = true
			}
			cold = append(cold, row)
		}
	}
	// A second DSH process can finish without a live edge or timestamp change.
	// The first cut of existing cold sessions is only a baseline.
	sort.Slice(cold, func(i, j int) bool { return cold[i].updated > cold[j].updated })
	for _, row := range cold[:min(5, len(cold))] {
		s := g.sessions[row.id]
		g.probe(row.id, s, s.historical)
	}
	if !lookup {
		g.periodic, g.seeded = true, true
	}
}

func (t *alertTracker) root(id string) (string, bool) {
	visited := map[string]bool{}
	current := id
	for !visited[current] {
		visited[current] = true
		s := t.sessions[current]
		known := s != nil && s.originKnown
		var parent string
		if !known {
			parent = t.client.route(current).parent
		} else if s.child {
			parent = s.parent
		}
		if parent == "" {
			if current == id {
				return "", known
			}
			return current, known
		}
		current = parent
	}
	return "", false
}
