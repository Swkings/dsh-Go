package workshop

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The fake keychain and hermetic RoundTripper never touch user state or open
// a socket, even when exercising the production origin checks.
type authorMemory struct{ value []byte }

func (m *authorMemory) Read() ([]byte, error) { return m.value, nil }
func (m *authorMemory) Write(b []byte) error  { m.value = b; return nil }
func (m *authorMemory) Delete() error         { m.value = nil; return nil }

func TestAuthorSessionForIsland(t *testing.T) {
	var l Library
	memory := &authorMemory{}
	l.author.store = memory
	if err := l.WithAuthor(func(id int64, login, token string) error {
		if id != 0 || login != "" || token != "" {
			t.Fatal("missing author got credentials")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	memory.value, _ = json.Marshal(author{42, "islander", "fixture", Origin, githubOrigin})
	err := l.WithAuthor(func(id int64, login, token string) error {
		if id != 42 || login != "islander" || token != "fixture" {
			t.Fatal("unexpected author")
		}
		_, err := l.authorAction(t.Context(), "", "authorLogout", object{"accountId": "42"})
		return err
	})
	if err == nil || err.Error() != "workshop_busy" {
		t.Fatal("logout raced the request", err)
	}
	if _, err := l.authorAction(t.Context(), "", "authorLogout", object{"accountId": "42"}); err != nil || memory.value != nil {
		t.Fatal("account remained locked", err)
	}
	memory.value = []byte("{}")
	if err := l.WithAuthor(func(int64, string, string) error { t.Fatal("invalid record used"); return nil }); err == nil {
		t.Fatal("invalid author ignored")
	}
}

type authorServer struct {
	t                              *testing.T
	account                        string
	posts, puts, gets, withdrawals int
	poll                           string
	status                         int
	loseReceipt, loseUpload        bool
	row                            submission
}

func (s *authorServer) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	enc := json.NewEncoder(w)
	auth := req.Header.Get("Authorization")
	path := req.URL.Path
	if req.URL.Scheme != "https" {
		s.t.Fatal("insecure request")
	}
	switch req.URL.Host {
	case "github.com":
		if auth != "" || req.Method != "POST" || req.ParseForm() != nil || req.Form.Get("client_id") != "public_id" || req.Form.Get("scope") != "" {
			s.t.Fatal("wrong GitHub request")
		}
		switch path {
		case "/login/device/code":
			enc.Encode(object{"device_code": "private-test-value", "user_code": "ABCD-1234", "verification_uri": githubOrigin + "/login/device", "expires_in": 900, "interval": 3})
		case "/login/oauth/access_token":
			if req.Form.Get("device_code") != "private-test-value" {
				s.t.Fatal("missing device secret")
			}
			if s.poll != "" {
				enc.Encode(object{"error": s.poll})
			} else {
				enc.Encode(object{"access_token": "fake_test_value", "scope": ""})
			}
		default:
			s.t.Fatal("wrong oauth endpoint")
		}
	case "api.github.com":
		if path != "/user" || auth != "Bearer fake_test_value" {
			s.t.Fatal("unexpected GitHub API request")
		}
		enc.Encode(object{"login": "Example", "id": 42})
	case "go.chimneys.ai":
		if path == "/api/workshop/v1/capabilities" {
			if auth != "" {
				s.t.Fatal("credential on public endpoint")
			}
			enc.Encode(object{"schema": 1, "account": object{"origin": s.account, "clientId": "public_id"}, "limits": object{"archiveBytes": marketLimit}, "features": object{"uploads": true}, "kinds": []string{"pet", "companion", "theme"}, "licenses": []string{"MIT"}, "categories": object{"theme": []string{"minimal"}}, "preview": object{"sources": []string{"theme-preview"}}})
			break
		}
		if auth != "Bearer fake_test_value" || req.Header.Get("X-Workshop-Account-Origin") != githubOrigin || req.Header.Get("X-Workshop-Supported-Kinds") != "pet,theme" {
			s.t.Fatal("author request credentials mismatch")
		}
		if s.status != 0 {
			if s.status == 307 {
				w.Header().Set("Location", "https://invalid.test")
			}
			w.WriteHeader(s.status)
			if s.status == 401 {
				enc.Encode(object{"error": "workshop_account_auth_invalid"})
			}
			break
		}
		const base = "/api/workshop/v1/submissions"
		switch {
		case path == base && req.Method == "POST":
			s.posts++
			data, err := io.ReadAll(req.Body)
			var m metadata
			var body object
			if err != nil || json.Unmarshal(data, &m) != nil || json.Unmarshal(data, &body) != nil || !m.Rights || !m.valid() || body["accountId"] != nil || req.Header.Get("Content-Type") != "application/json" {
				s.t.Fatal("invalid create body")
			}
			id := digest([]byte(githubOrigin + "\n42\n" + str(body["requestId"])))[:32]
			if s.row.ID != "" && s.row.ID != id {
				s.t.Fatal("created a second draft")
			}
			s.row = submission{ID: id, Status: "draft", Meta: m, Created: "2026-01-01T00:00:00Z", Updated: "2026-01-01T00:00:00Z"}
			s.row.Owner.ID, s.row.Owner.Origin = 42, githubOrigin
			w.WriteHeader(201)
			if s.loseReceipt {
				break
			}
			enc.Encode(object{"submission": s.row})
		case path == base+"/"+s.row.ID+"/archive" && req.Method == "PUT":
			s.puts++
			data, err := io.ReadAll(req.Body)
			if err != nil || digest(data) != s.row.Meta.SHA || len(data) != s.row.Meta.Size || req.Header.Get("Content-Type") != "application/zip" {
				s.t.Fatal("wrong archive snapshot")
			}
			p, err := unpack(data)
			if err != nil || p.entry.ID != s.row.Meta.ID || p.entry.Author != s.row.Meta.Author || p.entry.Source != s.row.Meta.Source || p.entry.License != s.row.Meta.License || bytes.Contains(data, []byte("local-only")) {
				s.t.Fatal("unsanitized or mismatched archive")
			}
			files, err := inspect(data)
			if err != nil || files["preview.png"] == nil || len(files) != 2 {
				s.t.Fatal("public preview missing")
			}
			s.row.Status = "pending"
			if s.loseUpload {
				break
			}
			enc.Encode(object{"submission": s.row})
		case path == base+"/"+s.row.ID && req.Method == "GET":
			s.gets++
			enc.Encode(object{"submission": s.row})
		case path == base && req.Method == "GET":
			if req.URL.Query().Get("limit") != "20" {
				s.t.Fatal("list missing page size")
			}
			enc.Encode(object{"submissions": []submission{s.row}, "nextCursor": nil})
		case path == base+"/"+s.row.ID+"/withdraw" && req.Method == "POST":
			var m object
			if json.NewDecoder(req.Body).Decode(&m) != nil || m["reason"] != "Replace design" {
				s.t.Fatal("withdrawal reason missing")
			}
			s.withdrawals++
			s.row.Status = "withdrawn"
			enc.Encode(object{"submission": s.row})
		default:
			s.t.Fatal("unexpected private workshop endpoint")
		}
	default:
		s.t.Fatal("untrusted redirect")
	}
	return w.Result(), nil
}

func authorFixture(t *testing.T) (*Library, string, *authorServer, *authorMemory) {
	l, dir := testLibrary(t)
	s := &authorServer{t: t, account: githubOrigin}
	mem := &authorMemory{}
	l.author.store = mem
	l.transport = s
	return l, dir, s, mem
}
func TestAuthorLogin(t *testing.T) {
	l, dir, s, mem := authorFixture(t)
	cmd := object{"action": "authorLogin", "worker": Origin, "account": githubOrigin}
	if _, err := l.Run(t.Context(), dir, cmd); err == nil || l.author.flow != nil {
		t.Fatal("login without consent")
	}
	cmd["consent"] = true
	login := run(t, l, dir, cmd)
	data, _ := json.Marshal(login)
	if bytes.Contains(data, []byte("private-test-value")) || login["userCode"] != "ABCD-1234" {
		t.Fatal("incorrect device flow exposure")
	}
	poll := object{"action": "authorPoll", "flowId": login["flowId"]}
	s.poll = "slow_down"
	l.author.flow.next = time.Now()
	if run(t, l, dir, poll)["wait"] != int64(8000) {
		t.Fatal("ignored slowdown")
	}
	s.poll = ""
	l.author.flow.next = time.Now()
	run(t, l, dir, poll)
	info := run(t, l, dir, object{"action": "authorSession"})
	data, _ = json.Marshal(info)
	if info["login"] != "Example" || info["accountId"] != "42" || mem.value == nil || bytes.Contains(data, []byte("fake_test_value")) {
		t.Fatal("session missing or leaked")
	}
	s.account = "https://invalid.test"
	list := object{"action": "authorList", "accountId": "42"}
	if _, err := l.Run(t.Context(), dir, list); err == nil || err.Error() != "workshop_account_origin" {
		t.Fatal("origin switch permitted")
	}
	s.account = githubOrigin
	s.status = 307
	if _, err := l.Run(t.Context(), dir, list); err == nil || mem.value == nil {
		t.Fatal("redirect accepted")
	}
	s.status = 401
	if _, err := l.Run(t.Context(), dir, list); err != authInvalid || mem.value != nil {
		t.Fatal("invalid credential not removed")
	}
}

func prepareFixture(t *testing.T, l *Library, dir string) string {
	t.Helper()
	data, _ := json.Marshal(author{42, "Example", "fake_test_value", Origin, githubOrigin})
	l.author.store.Write(data)
	archive := zipBytes(t, map[string][]byte{"theme.json": []byte(`{"schema":1,"id":"workspace","name":"Local","palette":{"seed":"#3030aa"}}`), "private.txt": []byte("local-only")})
	path := filepath.Join(dir, "in.zip")
	if os.WriteFile(path, archive, 0600) != nil {
		t.Fatal("fixture")
	}
	installed, err := l.Import(t.Context(), dir, path)
	if err != nil {
		t.Fatal(err)
	}
	run(t, l, dir, object{"action": "install", "importId": installed["importId"]})
	cmd := object{"action": "authorPrepare", "accountId": "42", "kind": "theme", "id": "workspace", "sha256": digest(archive),
		"metadata": object{"id": "published", "author": "Author", "title": object{"zh": "示例", "en": "Example"}, "version": "1.0.0", "minApp": "1.0.0", "category": "minimal", "tags": []string{"quiet"}, "license": "MIT", "source": "https://example.test", "previewSource": "theme-preview"}}
	plan := run(t, l, dir, cmd)
	if !strings.HasPrefix(str(plan["preview"]), "data:image/png;base64,") || len(plan["files"].([]string)) != 2 {
		t.Fatal("incomplete disclosure")
	}
	return str(plan["submissionId"])
}

func TestAuthorPublishResumeWithdraw(t *testing.T) {
	l, dir, s, mem := authorFixture(t)
	id := prepareFixture(t, l, dir)
	cmd := object{"action": "authorSubmit", "accountId": "42", "submissionId": id}
	if _, err := l.Run(t.Context(), dir, cmd); err == nil || s.posts != 0 {
		t.Fatal("published without rights")
	}
	s.loseReceipt = true
	cmd["rightsConfirmed"] = true
	if _, err := l.Run(t.Context(), dir, cmd); err != resultUnknown || s.posts != 1 || s.puts != 0 {
		t.Fatal("lost create not detected")
	}
	if _, err := l.Run(t.Context(), dir, cmd); err != pendingSubmission || s.posts != 1 {
		t.Fatal("second create not blocked")
	}
	l = &Library{transport: s, author: authorState{store: mem}}
	pending := obj(run(t, l, dir, object{"action": "authorSession"})["pending"])
	if pending["submissionId"] != id {
		t.Fatal("restart lost original submission")
	}
	cmd["action"] = "authorResume"
	s.loseUpload = true
	if _, err := l.Run(t.Context(), dir, cmd); err != resultUnknown || s.posts != 1 || s.puts != 1 || s.gets != 1 {
		t.Fatal("failed to recover draft")
	}
	result := run(t, l, dir, cmd)
	if result["submission"].(submission).Status != "pending" || s.posts != 1 || s.puts != 1 || s.gets != 2 {
		t.Fatal("resubmitted completed upload")
	}
	if run(t, l, dir, object{"action": "authorSession"})["pending"] != nil {
		t.Fatal("recovery still pending")
	}
	items := run(t, l, dir, object{"action": "authorList", "accountId": "42", "status": "pending"})["entries"].([]submission)
	if len(items) != 1 || items[0].ID != id {
		t.Fatal("unexpected list")
	}
	withdraw := object{"action": "authorWithdraw", "accountId": "42", "status": "pending", "submissionId": id, "updatedAt": s.row.Updated, "sha256": s.row.Meta.SHA, "reason": "Replace design", "confirmed": true}
	s.row.Status = "approved"
	if _, err := l.Run(t.Context(), dir, withdraw); err == nil || s.withdrawals != 0 {
		t.Fatal("withdrew release after status change")
	}
	withdraw["status"] = "approved"
	if row := run(t, l, dir, withdraw)["submission"].(submission); row.Status != "withdrawn" || s.withdrawals != 1 {
		t.Fatal("withdrawal failed")
	}
}

func TestAuthorBindsPendingAndOwner(t *testing.T) {
	l, dir, s, _ := authorFixture(t)
	id := prepareFixture(t, l, dir)
	cmd := object{"action": "authorSubmit", "accountId": "42", "submissionId": id, "rightsConfirmed": true}
	s.loseReceipt = true
	l.Run(t.Context(), dir, cmd)
	if os.WriteFile(filepath.Join(dir, "submission-42.zip"), []byte("changed"), 0600) != nil {
		t.Fatal("fixture")
	}
	cmd["action"] = "authorResume"
	if _, err := l.Run(t.Context(), dir, cmd); err == nil || s.puts != 0 {
		t.Fatal("changed archive sent")
	}
	s.row.Owner.ID = 11
	if _, err := l.Run(t.Context(), dir, object{"action": "authorList", "accountId": "42"}); err != badResponse {
		t.Fatal("accepted another author's submissions")
	}
	cmd["action"] = "authorForget"
	cmd["accountId"] = "11"
	if _, err := l.Run(t.Context(), dir, cmd); err != authRequired {
		t.Fatal("stale session cleared pending state")
	}
	cmd["accountId"] = "42"
	run(t, l, dir, cmd)
	if s.withdrawals != 0 {
		t.Fatal("local discard withdrew remotely")
	}
}
