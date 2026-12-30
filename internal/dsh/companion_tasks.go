package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"unicode/utf8"
)

const (
	taskPath    = companionPath + "/tasks"
	findTask    = "host.find_draft"
	compareTask = "host.compare_drafts"
	receiptTask = "host.receipts_to_sheet"
	notesTask   = "host.notes_to_todo"
)

var (
	taskID             = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	errTaskInvalid     = errors.New("companion/task-invalid-request")
	errTaskUnavailable = errors.New("companion/task-unavailable")
	errTaskStore       = errors.New("companion/task-store-mismatch")
	errTaskExecution   = errors.New("companion/task-execution-mismatch")
	errTaskConflict    = errors.New("companion/task-conflict")
	errTaskUnknown     = errors.New("companion/task-outcome-unknown")
)

// Task storage and memory storage have independent identities. No task
// operation takes a raw URL, and refreshing a task never submits a command.
func (c *Client) companionTasks(ctx context.Context, op string, p object) (object, error) {
	if c.paired || c.tunnel != nil {
		return nil, errTaskUnavailable
	}
	if op == "taskCapabilities" {
		return c.taskCapabilities(ctx)
	}
	store := str(p["hostStoreId"])
	if !taskID.MatchString(store) {
		return nil, errTaskInvalid
	}
	id, execution := str(p["taskId"]), str(p["hostExecutionId"])
	switch op {
	case "tasks":
		query := url.Values{"hostStoreId": {store}}
		if cursor := str(p["cursor"]); cursor != "" {
			query.Set("cursor", cursor)
		}
		page, err := c.taskRequest(ctx, "", query, nil)
		if err != nil {
			return nil, err
		}
		if list(page["tasks"]) == nil || page["nextCursor"] != nil && str(page["nextCursor"]) == "" {
			return nil, errProtocol
		}
		for _, row := range list(page["tasks"]) {
			if !validTaskRow(obj(row)) {
				return nil, errProtocol
			}
		}
		return page, nil
	case "taskFolder", "taskInput":
		return c.bindTask(ctx, op, store, p)
	}
	if !taskID.MatchString(id) || id == "capabilities" {
		return nil, errTaskInvalid
	}
	switch op {
	case "createTask":
		return c.createTask(ctx, store, id, p)
	case "task":
		task, err := c.task(ctx, store, id, execution)
		if err != nil {
			return nil, err
		}
		if _, reconcile := p["origin"]; reconcile && !sameTaskCreation(task, p) {
			return nil, errTaskExecution
		}
		return task, nil
	}
	if !taskID.MatchString(execution) {
		return nil, errTaskInvalid
	}
	switch op {
	case "taskWorkbook":
		return c.taskWorkbook(ctx, store, id, execution, obj(p["artifact"]))
	case "taskSource", "taskArtifact":
		return c.taskContent(ctx, op, store, id, execution, p)
	case "cancelTask", "amendTask":
		return c.changeTask(ctx, op, store, id, execution, p)
	case "taskApproval", "respondTaskApproval":
		return c.taskApproval(ctx, op, store, id, execution, p)
	case "runTaskForeground", "stopTaskForeground":
		return c.taskForeground(ctx, op, store, id, execution, p)
	}
	return nil, errTaskInvalid
}

func (c *Client) taskCapabilities(ctx context.Context) (object, error) {
	doc, err := c.taskRequest(ctx, "/capabilities", nil, nil)
	if err != nil {
		return nil, err
	}
	kinds := list(doc["kinds"])
	_, durable := doc["durableAcceptance"].(bool)
	_, artifacts := doc["artifactRead"].(bool)
	after := list(doc["afterExit"])
	if !durable || !artifacts || kinds == nil || len(after) != 1 || after[0] != "continue" || doc["pauseBehavior"] != "waiting" ||
		(doc["hostStoreId"] != nil && !taskID.MatchString(str(doc["hostStoreId"]))) ||
		len(kinds) > 0 && (doc["durableAcceptance"] != true || doc["hostStoreId"] == nil) {
		return nil, errProtocol
	}
	for _, field := range []string{"sourceRead", "notesForeground"} {
		if value, present := doc[field]; present {
			if _, ok := value.(bool); !ok {
				return nil, errProtocol
			}
		}
	}
	for _, kind := range kinds {
		switch kind {
		case findTask:
			if doc["sourceRead"] != true {
				return nil, errProtocol
			}
		case receiptTask:
			limits := obj(doc["receiptInputs"])
			if doc["artifactRead"] != true || limits["maxFiles"] != 4.0 || limits["maxBytes"] != 4194304.0 ||
				limits["maxPdfPages"] != 5.0 || limits["workbookBytes"] != 262144.0 || len(list(limits["formats"])) == 0 {
				return nil, errProtocol
			}
			seen := map[string]bool{}
			for _, format := range list(limits["formats"]) {
				name := str(format)
				if seen[name] || name != "md" && name != "txt" && name != "pdf" {
					return nil, errProtocol
				}
				seen[name] = true
			}
		case compareTask, notesTask:
		default:
			return nil, errProtocol
		}
	}
	return doc, nil
}

func (c *Client) supportsTask(ctx context.Context, store, kind string, foreground bool) error {
	capabilities, err := c.taskCapabilities(ctx)
	if err != nil {
		return err
	}
	kinds := list(capabilities["kinds"])
	if len(kinds) == 0 || kind != "" && !slices.Contains(kinds, any(kind)) || foreground && capabilities["notesForeground"] != true {
		return errTaskUnavailable
	}
	if capabilities["hostStoreId"] != store {
		return errTaskStore
	}
	return nil
}

func (c *Client) taskRequest(ctx context.Context, path string, query url.Values, post object) (object, error) {
	store := query.Get("hostStoreId")
	if post != nil {
		store = str(post["hostStoreId"])
	}
	limit := int64(1 << 20)
	switch path {
	case "/capabilities":
		limit = 4096
	case "/folders", "/inputs":
		if post != nil {
			limit = 16384
		}
	}
	raw, media, err := c.taskResponse(ctx, path, query, post, limit)
	if err != nil {
		return nil, err
	}
	var doc object
	if media != "application/json" || !utf8.Valid(raw) || json.Unmarshal(raw, &doc) != nil || doc["v"] != 1.0 {
		if post != nil {
			return nil, errTaskUnknown
		}
		return nil, errProtocol
	}
	if store != "" && doc["hostStoreId"] != store {
		if post != nil {
			return nil, errTaskUnknown
		}
		return nil, errTaskStore
	}
	return doc, nil
}

// The bridge returns 201 on first acceptance and 200 on a known request.
// A lost or malformed write receipt can only be reconciled by a GET.
func (c *Client) taskResponse(ctx context.Context, path string, query url.Values, post object, limit int64) ([]byte, string, error) {
	method := http.MethodGet
	var payload any
	if post != nil {
		method, payload = http.MethodPost, post
	}
	target := taskPath + path
	if len(query) != 0 {
		target += "?" + query.Encode()
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	res, err := c.request(ctx, method, target, payload)
	if err != nil {
		if post != nil {
			return nil, "", errTaskUnknown
		}
		return nil, "", companionFailure(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		if post != nil {
			return nil, "", errTaskUnknown
		}
		return nil, "", errProtocol
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode == http.StatusOK || post != nil && res.StatusCode == http.StatusCreated {
		return raw, media, nil
	}
	return nil, "", taskFailure(res.StatusCode, post != nil, raw)
}

// Do not expose a remote exception or its enclosed task snapshot.
func taskFailure(status int, write bool, raw []byte) error {
	if write && status >= 500 {
		return errTaskUnknown
	}
	var doc object
	if json.Unmarshal(raw, &doc) == nil {
		code := str(obj(doc["error"])["code"])
		switch code {
		case "companion/task-not-found", "companion/task-invalid-request", "companion/task-store-mismatch",
			"companion/task-input-unavailable", "companion/task-input-changed", "companion/task-unavailable",
			"companion/task-forbidden", "companion/task-execution-mismatch", "companion/task-conflict",
			"companion/task-source-not-found", "companion/task-artifact-not-found", "companion/task-artifact-changed",
			"companion/task-artifact-missing", "companion/task-artifact-unavailable":
			return errors.New(code)
		}
	}
	if status == 401 || status == 403 {
		return errors.New("companion/task-forbidden")
	}
	if write && status != 404 {
		return errTaskUnknown
	}
	return errTaskUnavailable
}
