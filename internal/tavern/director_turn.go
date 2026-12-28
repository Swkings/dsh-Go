package tavern

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// Freeze the plan before writing the user line. An asynchronous helper
// finishing in the middle of a group round belongs to the next turn.
func (run *modelTurn) captureDirector(main, helper Channel, generation string) {
	run.auxiliary = helper
	if strings.TrimSpace(helper.Model) == "" {
		run.auxiliary = main
	}
	path := strings.TrimSuffix(run.path, ".tree")
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	record, err := readDirector(path)
	if err != nil || record.Latest == nil {
		return
	}
	plan := record.Latest
	if plan.Source == 0 && generation == "regenerate" {
		return
	}
	packs, eligible := run.lib.eligibleDirector(path, run.t, run.parent, plan)
	if !eligible {
		return
	}
	run.director = plan
	if run.group != nil {
		packs.trackHost(run.packs, run.host)
		run.group.director = plan
	}
}

// A group can persist its first user line between selecting speakers and
// requesting their replies. Only the initial empty prefix admits a root plan.
func (run *modelTurn) replyPlan() *directorPlan {
	if run.director != nil && run.director.Source == 0 && run.parent != 0 {
		return nil
	}
	return run.director
}

func (run *modelTurn) directorTick(child int, finish string) (bool, error) {
	cfg := run.t[0].Director
	if run.more || cfg == nil || !cfg.Enabled || cfg.Every < 1 || (finish != "stop" && finish != "tool_calls") {
		return false, nil
	}
	if err := run.settleStory(child); err != nil {
		return false, err
	}
	cfg.Count++
	run.t.recordRun("director.tick", child, nil)
	return cfg.Count%cfg.Every == 0, nil
}

func (run *modelTurn) queueDirector() {
	path := strings.TrimSuffix(run.path, ".tree")
	l := run.lib
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	if _, err := l.enqueueDirector(context.Background(), path, run.host, run.t, run.auxiliary); err != nil {
		l.publishDirector(path, run.t.leaf(), nil, err)
	}
}

// Event IDs live on the committed speaker nodes. Failed speakers remain
// available, and switching branches restores that path's choices.
func (r *groupRoster) directorSelection(t tree, leaf int, members []GroupMember) []GroupMember {
	if r.director == nil {
		return nil
	}
	consumed := map[string]bool{}
	for i := leaf; i != 0; i = t[i].Parent {
		if key := t[i].DirectorEvent; key != "" {
			consumed[key] = true
		}
	}
	eligible := map[string]GroupMember{}
	for _, m := range members {
		eligible[m.CharacterID] = m
	}
	var selected []GroupMember
	r.directorEvents = map[string]string{}
	for i, event := range r.director.Output.Events {
		if event.Name != "group.speaker" {
			continue
		}
		key := r.director.ID + ":event:" + strconv.Itoa(i)
		if consumed[key] {
			continue
		}
		var data fields
		var id string
		if json.Unmarshal([]byte(event.Data), &data) != nil || json.Unmarshal(data["characterId"], &id) != nil {
			continue
		}
		if m, ok := eligible[id]; ok {
			r.directorEvents[id] = key
			selected = append(selected, m)
			delete(eligible, id)
		}
	}
	return selected
}
