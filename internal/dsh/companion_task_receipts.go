package dsh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
)

func taskNumber(value any) (int64, bool) {
	if n, ok := value.(int); ok {
		return int64(n), true
	}
	return integer(value)
}

func validTaskRow(row object) bool {
	rev, _ := integer(row["taskRev"])
	seq, _ := integer(row["runnerReceiptSeq"])
	return taskID.MatchString(str(row["taskId"])) && taskID.MatchString(str(row["hostExecutionId"])) &&
		rev > 0 && seq > 0 && str(row["kind"]) != "" && str(row["state"]) != ""
}

func taskSnapshot(doc object, id string) bool {
	return doc["taskId"] == id && validTaskRow(doc) && list(doc["steps"]) != nil && list(doc["artifacts"]) != nil
}

func (c *Client) task(ctx context.Context, store, id, execution string) (object, error) {
	doc, err := c.taskRequest(ctx, "/"+id, url.Values{"hostStoreId": {store}}, nil)
	if err != nil {
		return nil, err
	}
	if !taskSnapshot(doc, id) {
		return nil, errProtocol
	}
	if execution != "" && doc["hostExecutionId"] != execution {
		return nil, errTaskExecution
	}
	return doc, nil
}

func (c *Client) bindTask(ctx context.Context, op, store string, p object) (object, error) {
	path, kind := "/folders", ""
	wire := object{"v": 1, "hostStoreId": store}
	if op == "taskFolder" {
		wire["path"] = p["path"]
	} else {
		path, kind = "/inputs", compareTask
		if p["kind"] == receiptTask {
			kind, wire["kind"] = receiptTask, receiptTask
		} else if p["kind"] != nil && p["kind"] != compareTask {
			return nil, errTaskInvalid
		}
		wire["folderRef"], wire["name"] = p["folderRef"], p["name"]
	}
	if err := c.supportsTask(ctx, store, kind, false); err != nil {
		return nil, err
	}
	doc, err := c.taskRequest(ctx, path, nil, wire)
	if err != nil {
		return nil, err
	}
	if op == "taskFolder" {
		if !taskID.MatchString(str(doc["folderRef"])) || str(doc["displayPath"]) == "" {
			return nil, errTaskUnknown
		}
	} else if !taskInputMetadata(doc, kind, str(p["name"])) {
		return nil, errTaskUnknown
	}
	return doc, nil
}

// Binding returns metadata only. Receipt inputs alone may be PDFs or exceed
// the original draft comparison limit.
func taskInputMetadata(doc object, kind, name string) bool {
	size, ok := integer(doc["size"])
	if !ok || size < 0 || len(doc) != 7 || !taskID.MatchString(str(doc["sourceRef"])) ||
		doc["displayName"] != name || str(doc["version"]) == "" {
		return false
	}
	if size > 4194304 || kind == compareTask && size > 65536 {
		return false
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".md":
		return doc["mediaType"] == "text/markdown"
	case ".txt":
		return doc["mediaType"] == "text/plain"
	case ".pdf":
		return kind == receiptTask && doc["mediaType"] == "application/pdf"
	}
	return false
}

func (c *Client) createTask(ctx context.Context, store, id string, p object) (object, error) {
	kind := str(p["kind"])
	want := obj(p["origin"])
	item, ok := taskNumber(want["itemNo"])
	if !ok || item < 0 || kind == "" || str(want["sourceSessionId"]) == "" || !taskID.MatchString(str(want["messageId"])) {
		return nil, errTaskInvalid
	}
	if err := c.supportsTask(ctx, store, kind, kind == notesTask && p["afterExit"] == "pause"); err != nil {
		return nil, err
	}
	wire := object{
		"v": 1, "hostStoreId": store, "taskId": id, "taskRev": 1, "kind": kind,
		"origin": p["origin"], "hostSessionId": p["hostSessionId"], "args": p["args"],
		"deadlineAtMs": p["deadlineAtMs"], "afterExit": p["afterExit"], "allowQueue": p["allowQueue"],
	}
	doc, err := c.taskRequest(ctx, "", nil, wire)
	if err != nil {
		return nil, err
	}
	if !taskSnapshot(doc, id) || !sameTaskCreation(doc, p) {
		return nil, errTaskUnknown
	}
	return doc, nil
}

// A GET after a lost POST response has no known execution ID yet. Verify
// the same creation identity on both routes without resubmitting the work.
func sameTaskCreation(doc, p object) bool {
	origin, want := obj(doc["origin"]), obj(p["origin"])
	gotItem, ok := integer(origin["itemNo"])
	item, valid := taskNumber(want["itemNo"])
	session, specified := p["hostSessionId"].(string)
	sameSession := p["hostSessionId"] == nil && doc["hostSessionId"] == nil || specified && doc["hostSessionId"] == session
	return valid && ok && gotItem == item && sameSession && doc["originalCreatePresent"] == true &&
		doc["kind"] == str(p["kind"]) && origin["sourceSessionId"] == str(want["sourceSessionId"]) &&
		origin["messageId"] == str(want["messageId"])
}

func (c *Client) changeTask(ctx context.Context, op, store, id, execution string, p object) (object, error) {
	rev, _ := taskNumber(p["expectedTaskRev"])
	kind := str(p["kind"])
	if rev < 1 || !taskID.MatchString(str(p["operationId"])) || kind == "" {
		return nil, errTaskInvalid
	}
	// The Host CAS body has no execution id. Verify the selected execution
	// first; never manufacture a cancel record for a missing task.
	current, err := c.task(ctx, store, id, execution)
	if err != nil {
		return nil, err
	}
	if current["kind"] != kind || current["taskRev"] != float64(rev) {
		return nil, errTaskConflict
	}
	wire := object{
		"v": 1, "hostStoreId": store, "operationId": p["operationId"], "kind": kind,
		"expectedTaskRev": rev, "taskRev": rev + 1,
	}
	change := "/cancel"
	if op == "amendTask" {
		change = "/amend"
		wire["changes"] = p["changes"]
	}
	doc, err := c.taskRequest(ctx, "/"+id+change, nil, wire)
	if err != nil {
		return nil, err
	}
	gotRev, _ := integer(doc["taskRev"])
	if !taskSnapshot(doc, id) || doc["kind"] != kind || doc["hostExecutionId"] != execution ||
		gotRev != rev+1 || doc["cancelRequested"] != (op == "cancelTask") {
		return nil, errTaskUnknown
	}
	return doc, nil
}

// A cancelled or amended find may retain sources from earlier revisions.
// Resolve by original reference and execution, never by current filename.
func (c *Client) taskContent(ctx context.Context, op, store, id, execution string, p object) (object, error) {
	query := url.Values{"hostStoreId": {store}}
	path, key := "/artifacts/", "artifactId"
	source := op == "taskSource"
	if source {
		path, key = "/sources/", "sourceRef"
		query.Set("hostExecutionId", execution)
	}
	ref := str(p[key])
	if !taskID.MatchString(ref) {
		return nil, errTaskInvalid
	}
	doc, err := c.taskRequest(ctx, "/"+id+path+ref, query, nil)
	if err != nil {
		return nil, err
	}
	if doc["hostExecutionId"] != execution {
		return nil, errTaskExecution
	}
	if doc["taskId"] != id || doc[key] != ref ||
		doc["mediaType"] != "text/markdown" && doc["mediaType"] != "text/plain" {
		return nil, errProtocol
	}
	switch doc["status"] {
	case "available":
		if _, ok := doc["content"].(string); !ok || doc["reason"] != nil {
			return nil, errProtocol
		}
	case "missing", "changed", "unknown", "not_readable":
		if doc["content"] != nil || str(doc["reason"]) == "" {
			return nil, errProtocol
		}
	default:
		return nil, errProtocol
	}
	if source {
		rev, _ := integer(doc["taskRev"])
		_, hasReason := doc["reason"]
		if !hasReason || rev < 1 || doc["stepKey"] != "readInputs" || str(doc["relativePath"]) == "" ||
			str(doc["version"]) == "" || len(str(doc["content"])) > 65536 {
			return nil, errProtocol
		}
	}
	return doc, nil
}

const workbookType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

var (
	workbookHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
	workbookName = regexp.MustCompile(`(?i)^[^/\\\x00-\x1f\x7f]*\.xlsx$`)
)

func (c *Client) taskWorkbook(ctx context.Context, store, id, execution string, artifact object) (object, error) {
	const maxSize = 262144
	size, ok := taskNumber(artifact["size"])
	ref, hash := str(artifact["artifactId"]), str(artifact["sha256"])
	name := str(artifact["relativePath"])
	if !ok || size < 0 || size > maxSize || !taskID.MatchString(ref) || !workbookName.MatchString(name) ||
		artifact["mediaType"] != workbookType || !workbookHash.MatchString(hash) {
		return nil, errTaskInvalid
	}
	// An amended task may retain earlier workbooks. Match the exact selected
	// artifact on this execution before using its name in the Save dialog.
	task, err := c.task(ctx, store, id, execution)
	if err != nil {
		return nil, err
	}
	var listed object
	for _, entry := range list(task["artifacts"]) {
		if obj(entry)["artifactId"] == ref {
			listed = obj(entry)
			break
		}
	}
	if task["kind"] != receiptTask || listed == nil || listed["stepKey"] != "writeSheet" || listed["mediaType"] != workbookType {
		return nil, errors.New("companion/task-artifact-not-found")
	}
	if listed["relativePath"] != name || listed["size"] != float64(size) || listed["sha256"] != hash {
		return nil, errors.New("companion/task-artifact-changed")
	}
	query := url.Values{"hostStoreId": {store}, "hostExecutionId": {execution}}
	raw, media, err := c.taskResponse(ctx, "/"+id+"/artifacts/"+ref+"/content", query, nil, maxSize)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	if media != workbookType || int64(len(raw)) != size || hex.EncodeToString(digest[:]) != hash {
		return nil, errProtocol
	}
	return object{"artifactId": ref, "relativePath": name, "mediaType": media, "size": size, "sha256": hash, "content": raw}, nil
}
