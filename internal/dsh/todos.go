package dsh

type TodoItem struct {
	Content string `json:"content"`
	Status  string `json:"status"`
}

type todoProjection struct {
	after int64
	items []TodoItem
}

func (p *todoProjection) seed(projections object) {
	p.after = -1
	// A null value is a cleared list. Only a missing key allows replay of
	// records already covered by the other projections.
	if raw, present := obj(projections["values"])["todos"]; present {
		p.items = todoItems(raw)
		if seq, ok := integer(projections["asOfSeq"]); ok {
			p.after = seq
		}
	}
}

func (p *todoProjection) observe(e object, seq int64) {
	if seq <= p.after {
		return
	}
	switch e["type"] {
	case "turn/start":
		p.items = nil
	case "todo/write":
		p.items = todoItems(obj(e["data"])["todos"])
	}
}

func todoItems(raw any) []TodoItem {
	var items []TodoItem
	for _, entry := range list(raw) {
		item := obj(entry)
		status := str(item["status"])
		if status != "completed" && status != "in_progress" {
			status = "pending"
		}
		items = append(items, TodoItem{Content: str(item["content"]), Status: status})
	}
	return items
}
