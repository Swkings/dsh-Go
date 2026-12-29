package host

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
)

const agentChunkSize = 2 << 20

var (
	errFileStale   = errors.New("agent-file/stale")
	errFileInvalid = errors.New("agent-file/invalid")
	errFileStage   = errors.New("agent-file/failed")
	errFileUnknown = errors.New("agent-file/unknown")
)

// One in-flight draft per attachment. Upload handles and published paths never
// come from the request and cannot follow the same key into a new attachment.
type agentFileScope struct {
	mu                        sync.Mutex
	key, instance, scope, dir string
	id                        string
	files                     []agentUpload
	sent                      bool
	input                     [sha256.Size]byte
	placement                 string
}

type agentUpload struct {
	name, upload, path string
	size, offset       int
	chunks             [][sha256.Size]byte
	failed             bool
}

func (ch *Channel) attachFiles(view fields) {
	key, _ := view["key"].(string)
	instance, _ := view["instanceId"].(string)
	scope, _ := view["fileScope"].(string)
	cwd, _ := view["cwd"].(string)
	caps, _ := view["capabilities"].(fields)
	if !ch.local || ch.tunnel != nil || caps["fileUploads"] != float64(1) || key == "" || instance == "" || scope == "" || !filepath.IsAbs(cwd) || strings.ContainsAny(cwd, "\r\n\x00") {
		delete(view, "fileScope")
		return
	}
	ch.files.Store(key, &agentFileScope{key: key, instance: instance, scope: scope, dir: filepath.Join(cwd, ".dsh-go", "uploads")})
}

func (s *agentFileScope) command() fields {
	return fields{"key": s.key, "fileScope": s.scope, "expectedInstanceId": s.instance}
}

func (ch *Channel) agentFile(ctx context.Context, op string, args fields) (fields, error) {
	key, _ := args["key"].(string)
	value, ok := ch.files.Load(key)
	if !ch.local || ch.tunnel != nil || !ch.Alive() || !ok {
		return nil, errFileStale
	}
	s := value.(*agentFileScope)
	if s.scope != args["fileScope"] || s.instance != args["instanceId"] {
		return nil, errFileStale
	}
	id, _ := args["clientMessageId"].(string)
	if id == "" || len(id) > 256 {
		return nil, errFileInvalid
	}
	if !s.mu.TryLock() {
		return nil, errors.New("agent-file/busy")
	}
	defer s.mu.Unlock()
	switch op {
	case "agent-file-stage":
		return s.stage(ctx, ch, args, id)
	case "agent-file-cancel":
		if id != s.id || s.sent {
			return nil, errFileStale
		}
		if err := s.discard(ctx, ch); err != nil {
			return nil, err
		}
		return fields{"cancelled": true}, nil
	default:
		if id != s.id {
			return nil, errFileStale
		}
		return s.submit(ctx, ch, args)
	}
}

// Cancellation never removes a published file. The Host also releases any
// unfinished upload when the attachment or WebSocket goes away.
func (s *agentFileScope) discard(ctx context.Context, ch *Channel) error {
	n := len(s.files)
	if n == 0 || s.files[n-1].path != "" {
		return nil
	}
	if upload := s.files[n-1].upload; upload != "" {
		cmd := s.command()
		cmd["discard"], cmd["upload"] = true, upload
		result, err := ch.request(ctx, "put-file", cmd)
		if (err != nil && err.Error() != "not-found") || (err == nil && result["discarded"] != true) {
			return errFileStage
		}
	}
	s.files = s.files[:n-1]
	return nil
}

func fileNumber(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		if float64(int(n)) == n {
			return int(n)
		}
	}
	return -1
}

func (s *agentFileScope) stage(ctx context.Context, ch *Channel, args fields, id string) (fields, error) {
	index, size, offset := fileNumber(args["index"]), fileNumber(args["size"]), fileNumber(args["offset"])
	name, _ := args["name"].(string)
	name = strings.TrimSpace(name)
	data, _ := args["data"].(string)
	if index < 0 || index >= 9 || size < 1 || size > 200<<20 || offset < 0 || offset >= size || offset%agentChunkSize != 0 ||
		name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\:") || len(utf16.Encode([]rune(name))) > 200 ||
		strings.IndexFunc(name, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
		return nil, errFileInvalid
	}
	n := min(agentChunkSize, size-offset)
	if len(data) != base64.StdEncoding.EncodedLen(n) {
		return nil, errFileInvalid
	}
	chunk, err := base64.StdEncoding.Strict().DecodeString(data)
	if err != nil || len(chunk) != n {
		return nil, errFileInvalid
	}
	if s.id != id {
		if index != 0 || offset != 0 {
			return nil, errFileInvalid
		}
		if err := s.discard(ctx, ch); err != nil {
			return nil, err
		}
		s.id, s.files, s.sent = id, nil, false
	}
	if index > len(s.files) {
		return nil, errFileInvalid
	}
	if index == len(s.files) {
		if s.sent || offset != 0 || (index > 0 && s.files[index-1].path == "") {
			return nil, errFileInvalid
		}
		total := size
		for _, f := range s.files {
			total += f.size
		}
		if total > 400<<20 {
			return nil, errFileInvalid
		}
		s.files = append(s.files, agentUpload{name: name, size: size})
	}
	f := &s.files[index]
	if f.name != name || f.size != size || offset > f.offset || f.failed {
		return nil, errFileInvalid
	}
	digest := sha256.Sum256(chunk)
	more := offset+n < size
	// An identical retry can replay acknowledged chunks without appending
	// them twice or publishing a second numbered copy.
	if offset < f.offset {
		if f.chunks[offset/agentChunkSize] != digest {
			return nil, errFileInvalid
		}
		return fields{"complete": !more}, nil
	}
	cmd := s.command()
	cmd["name"], cmd["data"], cmd["more"] = name, data, more
	if f.upload != "" {
		cmd["upload"] = f.upload
	}
	f.failed = true // An ambiguous append must be discarded before another write.
	result, err := ch.request(ctx, "put-file", cmd)
	if err != nil {
		return nil, errFileStage
	}
	if current, _ := ch.files.Load(s.key); current != s {
		return nil, errFileStale
	}
	if more {
		upload, _ := result["upload"].(string)
		if upload == "" || len(upload) > 64 || (f.upload != "" && f.upload != upload) || result["path"] != nil {
			return nil, errFileStage
		}
		f.upload = upload
	} else {
		path, _ := result["path"].(string)
		if result["upload"] != nil || !s.validPath(path, name) {
			return nil, errFileStage
		}
		f.path, f.upload = path, ""
	}
	f.failed = false
	f.offset += n
	f.chunks = append(f.chunks, digest)
	return fields{"complete": !more}, nil
}

// A collision is numbered by the Host before the extension, starting at 2.
func (s *agentFileScope) validPath(path, name string) bool {
	leaf := filepath.Base(path)
	if path != filepath.Join(s.dir, leaf) {
		return false
	}
	if leaf == name {
		return true
	}
	ext := filepath.Ext(name)
	if ext == name {
		ext = ""
	}
	prefix := strings.TrimSuffix(name, ext) + "-"
	serial, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(leaf, prefix), ext))
	return err == nil && serial >= 2 && leaf == prefix+strconv.Itoa(serial)+ext
}
