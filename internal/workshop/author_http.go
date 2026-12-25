package workshop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

const (
	githubOrigin = "https://github.com"
	authorAPI    = Origin + "/api/workshop/v1"
)

var (
	badResponse     = errors.New("workshop_bad_response")
	badMetadata     = errors.New("workshop_bad_metadata")
	authInvalid     = errors.New("workshop_account_auth_invalid")
	authRequired    = errors.New("workshop_account_auth_required")
	authUnavailable = errors.New("workshop_account_unavailable")
	resultUnknown   = errors.New("workshop_result_unknown")
	workerError     = regexp.MustCompile(`^workshop_[a-z_0-9]+$`)
)

// Public catalog and GitHub requests cannot inherit author credentials. Only
// the fixed Worker origin ever receives the consented GitHub access token.
func (l *Library) request(ctx context.Context, req *http.Request, dst any, limit int) error {
	client := http.Client{Transport: l.transport, Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req.WithContext(ctx))
	worker := req.URL.Host == "go.chimneys.ai"
	mutation := worker && req.Method != "GET"
	if err != nil {
		if mutation {
			return resultUnknown
		}
		return network
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || len(data) > limit || !strict(data) {
		if mutation {
			return resultUnknown
		}
		return badResponse
	}
	if res.StatusCode != 200 && !(worker && req.Method == "POST" && res.StatusCode == 201) && !(req.URL.Host == "github.com" && res.StatusCode == 400) {
		if !worker {
			if res.StatusCode == 401 {
				return authInvalid
			}
			return authUnavailable
		}
		var msg struct{ Error string }
		if json.Unmarshal(data, &msg) == nil && workerError.MatchString(msg.Error) {
			switch msg.Error {
			case "workshop_account_auth_invalid":
				return authInvalid
			case "workshop_not_found":
				return missing
			}
			return errors.New(msg.Error)
		}
		if mutation {
			return resultUnknown
		}
		return network
	}
	if json.Unmarshal(data, dst) != nil {
		if mutation {
			return resultUnknown
		}
		return badResponse
	}
	return nil
}

type capabilities struct {
	Schema          int
	Account         struct{ Origin, ClientID string }
	Features        struct{ Uploads bool }
	Kinds, Licenses []string
	Categories      map[string][]string
	Limits          struct{ ArchiveBytes int }
	Preview         struct {
		Sources          []string
		PetIdleDownscale bool
	}
}

func (l *Library) capabilities(ctx context.Context) (capabilities, error) {
	req, _ := http.NewRequest("GET", authorAPI+"/capabilities", nil)
	var caps capabilities
	if err := l.request(ctx, req, &caps, 1<<20); err != nil {
		return caps, err
	}
	if caps.Account.Origin != githubOrigin {
		return caps, errors.New("workshop_account_origin")
	}
	if caps.Schema != 1 || caps.Limits.ArchiveBytes < 1 || len(caps.Kinds) == 0 || len(caps.Licenses) == 0 {
		return caps, badResponse
	}
	return caps, nil
}

func (l *Library) worker(ctx context.Context, user author, method, path string, body any, dst any) error {
	var data []byte
	var contentType string
	switch v := body.(type) {
	case nil:
	case []byte:
		data = v
		contentType = "application/zip"
	default:
		var err error
		if data, err = json.Marshal(body); err != nil {
			return badMetadata
		}
		contentType = "application/json"
	}
	req, err := http.NewRequest(method, authorAPI+"/submissions"+path, bytes.NewReader(data))
	if err != nil {
		return badMetadata
	}
	req.Header.Set("Authorization", "Bearer "+user.Token)
	req.Header.Set("X-Workshop-Account-Origin", githubOrigin)
	req.Header.Set("X-Workshop-Supported-Kinds", "pet,theme")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	err = l.request(ctx, req, dst, 8<<20)
	if err == authInvalid {
		if remove := l.author.store.Delete(); remove != nil {
			return remove
		}
		l.author.preview = nil
	}
	return err
}
