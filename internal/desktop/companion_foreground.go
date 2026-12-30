package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"sync"

	"github.com/Swkings/dsh-Go/internal/vault"
)

// A Host snapshot is visible to every owner. Only the installation that
// recorded the original selection can offer to resume its foreground work.
type foregroundNotes struct {
	mu    sync.Mutex
	store vault.Store
}

type noteSelection struct {
	Origin, Args, Folders map[string]any
	Execution             string
}

var (
	errNoteStorage = errors.New("companion/task-storage")
	errNoteOwner   = errors.New("companion/task-conflict")
)

func noteKey(p map[string]any) string {
	store, _ := p["hostStoreId"].(string)
	id, _ := p["taskId"].(string)
	return store + "\x00" + id
}

func (n *foregroundNotes) read() (map[string]noteSelection, error) {
	if n.store == nil {
		return nil, errNoteStorage
	}
	data, err := n.store.Read()
	all := make(map[string]noteSelection)
	if err != nil || data != nil && (json.Unmarshal(data, &all) != nil || all == nil) {
		return nil, errNoteStorage
	}
	return all, nil
}

func (n *foregroundNotes) save(all map[string]noteSelection) error {
	data, err := json.Marshal(all)
	if err != nil || n.store.Write(data) != nil {
		return errNoteStorage
	}
	return nil
}

func (n *foregroundNotes) prepare(op string, p map[string]any) error {
	if op != "runTaskForeground" && !((op == "createTask" || op == "task") && p["kind"] == "host.notes_to_todo" && p["afterExit"] == "pause") {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	all, err := n.read()
	if err != nil {
		return err
	}
	k := noteKey(p)
	sel, known := all[k]
	origin, _ := p["origin"].(map[string]any)
	switch op {
	case "createTask":
		folders, _ := p["foregroundFolders"].(map[string]any)
		input, _ := folders["input"].(string)
		output, _ := folders["output"].(string)
		args, _ := p["args"].(map[string]any)
		if known || input == "" || output == "" || origin == nil || args == nil {
			return errNoteOwner
		}
		// Persist before POST so losing its response does not lose the source.
		original := maps.Clone(origin)
		original["sourceSessionId"] = rand.Text()
		all[k] = noteSelection{Origin: original, Args: args, Folders: map[string]any{"input": input, "output": output}}
		if err := n.save(all); err != nil {
			return err
		}
		delete(p, "foregroundFolders")
		p["origin"] = original
	case "task":
		// Reconciliation still verifies the caller's message and item number.
		if !known || origin == nil {
			return errNoteOwner
		}
		original := maps.Clone(origin)
		original["sourceSessionId"] = sel.Origin["sourceSessionId"]
		p["origin"] = original
	case "runTaskForeground":
		if !known || sel.Execution == "" || p["hostExecutionId"] != sel.Execution || !reflect.DeepEqual(origin, sel.Origin) {
			return errNoteOwner
		}
		p["expectedArgs"] = sel.Args
	}
	return nil
}

func (n *foregroundNotes) project(doc map[string]any) error {
	// Never trust local-only flags or paths supplied by the network.
	delete(doc, "canRunForeground")
	delete(doc, "foregroundFolders")
	delete(doc, "foregroundStorageError")
	agreement, _ := doc["agreement"].(map[string]any)
	if doc["kind"] != "host.notes_to_todo" || agreement["afterExit"] != "pause" {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	all, err := n.read()
	if err != nil {
		return err
	}
	k := noteKey(doc)
	sel, ok := all[k]
	if !ok || !reflect.DeepEqual(doc["origin"], sel.Origin) || doc["originalCreatePresent"] != true {
		return nil
	}
	execution, _ := doc["hostExecutionId"].(string)
	if sel.Execution != "" && sel.Execution != execution {
		return nil
	}
	switch doc["state"] {
	case "done", "failed", "partial", "cancelled":
		delete(all, k)
		return n.save(all)
	}
	if doc["cancelRequested"] != false || !reflect.DeepEqual(agreement["args"], sel.Args) {
		return nil
	}
	if sel.Execution == "" {
		sel.Execution = execution
		all[k] = sel
		if err := n.save(all); err != nil {
			return err
		}
	}
	doc["canRunForeground"] = true
	doc["foregroundFolders"] = sel.Folders
	return nil
}
