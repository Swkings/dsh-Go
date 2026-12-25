package dsh

type TimelineTarget struct {
	Kind   string `json:"kind"`
	Tree   string `json:"tree,omitempty"`
	Task   string `json:"task,omitempty"`
	Report string `json:"report,omitempty"`
}

// The session comes from the active conversation. Only fields belonging
// to the selected action are sent to the owner channel.
type TimelineEdit struct {
	Action   string         `json:"action"`
	ID       string         `json:"id,omitempty"`
	Content  string         `json:"content,omitempty"`
	Copy     bool           `json:"copy,omitempty"`
	Continue bool           `json:"continue,omitempty"`
	Tree     string         `json:"tree,omitempty"`
	Task     string         `json:"task,omitempty"`
	Draft    *bool          `json:"draft,omitempty"`
	Target   TimelineTarget `json:"target,omitzero"`
	Intent   string         `json:"intent,omitempty"`
	Text     string         `json:"text,omitempty"`
	Delivery string         `json:"delivery,omitempty"`
	Priority string         `json:"priority,omitempty"`
}

type TimelineReply struct {
	Text      string `json:"text"`
	CreatedAt int64  `json:"createdAt"`
}

type TimelineControlOutcome struct {
	Status string `json:"status"`
	At     int64  `json:"at"`
}

type TimelineControlReceipt struct {
	Action   string                  `json:"action"`
	Delivery string                  `json:"delivery"`
	Outcome  *TimelineControlOutcome `json:"outcome,omitempty"`
}

type TimelineAnnotation struct {
	ID        string                  `json:"id"`
	Target    TimelineTarget          `json:"target"`
	Text      string                  `json:"text"`
	CreatedAt int64                   `json:"createdAt"`
	Reply     *TimelineReply          `json:"reply,omitempty"`
	Control   *TimelineControlReceipt `json:"control,omitempty"`
}

type TimelineResult struct {
	Action     string              `json:"action"`
	Tree       string              `json:"tree,omitempty"`
	Reused     bool                `json:"reused"`
	Notified   bool                `json:"notified"`
	Removed    bool                `json:"removed"`
	Draft      bool                `json:"draft"`
	Annotation *TimelineAnnotation `json:"annotation,omitempty"`
	Dispatch   bool                `json:"dispatch"`
	Context    any                 `json:"context,omitempty"`
}

func (e TimelineEdit) result(value object) (*TimelineResult, error) {
	if value["action"] != e.Action {
		return nil, errProtocol
	}
	result := &TimelineResult{Action: e.Action}
	switch e.Action {
	case "import":
		tree := str(value["tree"])
		reused, r := value["reused"].(bool)
		notified, n := value["notified"].(bool)
		if tree == "" || !r || !n {
			return nil, errProtocol
		}
		result.Tree, result.Reused, result.Notified = tree, reused, notified
	case "remove":
		removed, r := value["removed"].(bool)
		notified, n := value["notified"].(bool)
		draft, d := value["draft"].(bool)
		if !r || !n || (!d && value["draft"] != nil) {
			return nil, errProtocol
		}
		result.Removed, result.Notified, result.Draft = removed, notified, draft
	case "annotate", "control":
		note, err := readTimelineAnnotation(obj(value["annotation"]))
		if err != nil {
			return nil, err
		}
		if e.Action == "control" {
			dispatch, ok := value["dispatch"].(bool)
			// A pending request may be returned under its original ID.
			// Only a fresh request can authorize a follow-up prompt.
			if !ok || note.Control == nil {
				return nil, errProtocol
			}
			if dispatch && (note.Control.Action != e.Intent || note.Control.Delivery != "sending" ||
				note.Control.Outcome != nil || note.Reply != nil) {
				return nil, errProtocol
			}
			result.Dispatch = dispatch
		} else if note.Control != nil {
			return nil, errProtocol
		}
		if result.Dispatch || e.Action == "annotate" && note.Reply == nil {
			if note.ID != e.ID || note.Target != e.Target || note.Text != e.Text {
				return nil, errProtocol
			}
		}
		result.Annotation, result.Context = note, value["context"]
	}
	return result, nil
}

func readTimelineAnnotation(row object) (*TimelineAnnotation, error) {
	t := obj(row["target"])
	target := TimelineTarget{Kind: str(t["kind"]), Tree: str(t["tree"]), Task: str(t["task"]), Report: str(t["report"])}
	created, ok := integer(row["createdAt"])
	if !ok || !target.valid() || str(row["id"]) == "" || str(row["text"]) == "" {
		return nil, errProtocol
	}
	note := &TimelineAnnotation{ID: str(row["id"]), Text: str(row["text"]), Target: target, CreatedAt: created}
	if row["reply"] != nil {
		reply := obj(row["reply"])
		at, ok := integer(reply["createdAt"])
		if !ok || str(reply["text"]) == "" {
			return nil, errProtocol
		}
		note.Reply = &TimelineReply{Text: str(reply["text"]), CreatedAt: at}
	}
	if row["control"] != nil {
		control := obj(row["control"])
		action, delivery := str(control["action"]), str(control["delivery"])
		if action == "" || delivery == "" {
			return nil, errProtocol
		}
		note.Control = &TimelineControlReceipt{Action: action, Delivery: delivery}
		if control["outcome"] != nil {
			outcome := obj(control["outcome"])
			at, ok := integer(outcome["at"])
			if !ok || str(outcome["status"]) == "" {
				return nil, errProtocol
			}
			note.Control.Outcome = &TimelineControlOutcome{Status: str(outcome["status"]), At: at}
		}
	}
	return note, nil
}
