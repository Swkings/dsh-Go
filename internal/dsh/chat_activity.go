package dsh

// Progress belongs to this mux generation. A session that disappeared while
// offline can still have an alert cursor, but cannot inherit a running badge.
type chatRun struct {
	classified, root, running bool
}

func (g *alertGeneration) setLive(on, ok bool) {
	if !ok {
		g.preferences = nil
	}
	if on != g.live {
		g.live, g.checkRuns = on, on && len(g.runs) > 0
	}
}

// One read covers all starts accumulated while the switch was off. A
// duplicate preference or status must not retry an unresolved lookup.
func (g *alertGeneration) lookupRuns() {
	// A disable may already be queued alongside the status.
	select {
	case on, ok := <-g.preferences:
		g.setLive(on, ok)
	default:
	}
	g.checkRuns = false
	if !g.live {
		return
	}
	for _, run := range g.runs {
		if run.running && !run.classified {
			g.lookup = true
			g.refresh()
			return
		}
	}
}

func (g *alertGeneration) runEdge(edge alertEdge) {
	row := edge.row
	previous := g.runs[row.id]
	switch edge.kind {
	case "added":
		g.runSummary(row, false)
	case "removed":
		// A late list or status cannot revive this row until it is attached again.
		g.setRun(row.id, chatRun{classified: true}, 0)
	case "status":
		if g.live && row.running && !previous.classified && !previous.running && g.dirty == nil {
			g.checkRuns = true
		}
		previous.running = row.running
		g.setRun(row.id, previous, 0)
	}
}

func (g *alertGeneration) runSummary(row alertSummary, newerEdge bool) {
	previous, found := g.runs[row.id]
	if newerEdge && previous.classified {
		return
	}
	if newerEdge && found || !row.hasStatus {
		// A late list can supply ancestry for the first status but never
		// replace that status or date this run from an earlier round.
		row.running, row.updated = previous.running, 0
	}
	g.setRun(row.id, chatRun{classified: true, root: row.root, running: row.running}, row.updated)
}

func (g *alertGeneration) setRun(id string, next chatRun, since int64) {
	old := g.runs[id]
	g.runs[id] = next
	if (old.root && old.running) == (next.root && next.running) {
		return
	}
	if next.root && next.running {
		g.emit(ChatAlert{Kind: "running", SessionID: id, Since: max(0, since)})
	} else {
		g.emit(ChatAlert{Kind: "idle", SessionID: id})
	}
}
