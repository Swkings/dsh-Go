package dsh

import (
	"encoding/json"
	"io"
	"mime/multipart"
)

// The paths are relative to result.value. Each part must replace exactly
// one null placeholder, including an empty path for a binary root.
func binaryResponse(r io.Reader, boundary string) (object, error) {
	reader := multipart.NewReader(r, boundary)
	fields := map[string][]byte{}
	for {
		p, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := p.FormName()
		if name == "" || fields[name] != nil {
			return nil, errProtocol
		}
		fields[name], err = io.ReadAll(p)
		if err != nil {
			return nil, err
		}
	}
	var envelope object
	if err := json.Unmarshal(fields["metadata"], &envelope); err != nil {
		return nil, errProtocol
	}
	delete(fields, "metadata")
	result := obj(envelope["result"])
	attachments := list(envelope["attachments"])
	if result["ok"] != true || len(attachments) == 0 {
		return nil, errProtocol
	}
	for _, item := range attachments {
		ref := obj(item)
		key := str(ref["part"])
		path, ok := ref["path"].([]any)
		if !ok || ref["codec"] != "bytes" || fields[key] == nil {
			return nil, errProtocol
		}
		if err := putBytes(result, append([]any{"value"}, path...), fields[key]); err != nil {
			return nil, err
		}
		delete(fields, key)
	}
	if len(fields) > 0 {
		return nil, errProtocol
	}
	return envelope, nil
}

func putBytes(container any, path []any, b []byte) error {
	for i, key := range path {
		switch parent := container.(type) {
		case object:
			k, ok := key.(string)
			if !ok {
				return errProtocol
			}
			container, ok = parent[k]
			if !ok {
				return errProtocol
			}
			if i == len(path)-1 && container == nil {
				parent[k] = b
				return nil
			}
		case []any:
			k, ok := integer(key)
			if !ok || k < 0 || k >= int64(len(parent)) {
				return errProtocol
			}
			container = parent[k]
			if i == len(path)-1 && container == nil {
				parent[k] = b
				return nil
			}
		default:
			return errProtocol
		}
	}
	return errProtocol
}
