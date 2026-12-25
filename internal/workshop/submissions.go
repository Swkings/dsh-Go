package workshop

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
)

var submissionID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var states = []string{"draft", "pending", "approved", "rejected", "withdrawn"}

type metadata struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Version string `json:"version"`
	MinApp  string `json:"minApp"`
	Title   struct {
		Zh string `json:"zh"`
		En string `json:"en"`
	} `json:"title"`
	Author      string   `json:"author"`
	License     string   `json:"license"`
	Source      string   `json:"source"`
	Category    string   `json:"category,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Preview     string   `json:"previewSource,omitempty"`
	SHA         string   `json:"sha256"`
	Size        int      `json:"size"`
	Rights      bool     `json:"rightsConfirmed"`
}

func (m metadata) valid() bool {
	return (m.Kind == "theme" || m.Kind == "pet" || m.Kind == "companion") && validID(m.ID) && validVersion(m.Version) && validVersion(m.MinApp) && text(m.Title.Zh, 120) && text(m.Title.En, 120) && text(m.Author, 256) && text(m.License, 100) && validSource(m.Source) && validTags(m.Tags) && (m.Description == "" || text(m.Description, 512)) && (m.Category == "" || validID(m.Category))
}

type decision struct {
	At     string `json:"at"`
	Reason string `json:"reason"`
}

type submission struct {
	ID    string `json:"submissionId"`
	Owner struct {
		Origin string `json:"accountOrigin"`
		ID     int64  `json:"accountId"`
	} `json:"owner"`
	Meta       metadata  `json:"metadata"`
	Status     string    `json:"status"`
	Created    string    `json:"createdAt"`
	Updated    string    `json:"updatedAt"`
	Review     *decision `json:"review,omitempty"`
	Withdrawal *decision `json:"withdrawal,omitempty"`
}

func (s submission) valid(u author) bool {
	_, a := timestamp(s.Created)
	_, b := timestamp(s.Updated)
	return submissionID.MatchString(s.ID) && s.Owner.ID == u.ID && s.Owner.Origin == githubOrigin && slices.Contains(states, s.Status) && s.Meta.valid() && s.Meta.Rights && hashPattern.MatchString(s.Meta.SHA) && s.Meta.Size > 0 && s.Meta.Size <= marketLimit && a && b
}

func (l *Library) submissions(ctx context.Context, u author, caps capabilities, cmd object) (object, error) {
	query := url.Values{"limit": {"20"}}
	if status := str(cmd["status"]); status != "" {
		if !slices.Contains(states, status) {
			return nil, badMetadata
		}
		query.Set("status", status)
	}
	if cursor := str(cmd["cursor"]); cursor != "" {
		if !submissionID.MatchString(cursor) {
			return nil, badMetadata
		}
		query.Set("cursor", cursor)
	}
	var page struct {
		Submissions []submission
		NextCursor  string
	}
	if err := l.worker(ctx, u, "GET", "?"+query.Encode(), nil, &page); err != nil {
		return nil, err
	}
	if page.Submissions == nil || len(page.Submissions) > 20 || page.NextCursor != "" && (!submissionID.MatchString(page.NextCursor) || page.NextCursor == cmd["cursor"]) {
		return nil, badResponse
	}
	for _, s := range page.Submissions {
		if !s.valid(u) {
			return nil, badResponse
		}
	}
	return object{"entries": page.Submissions, "next": page.NextCursor, "uploads": caps.Features.Uploads, "kinds": caps.Kinds, "licenses": caps.Licenses, "categories": caps.Categories, "previews": caps.Preview.Sources}, nil
}

func (l *Library) record(ctx context.Context, u author, method, path, id string, body any) (submission, error) {
	var result struct{ Submission submission }
	if err := l.worker(ctx, u, method, path, body, &result); err != nil {
		return submission{}, err
	}
	s := result.Submission
	if s.ID != id || !s.valid(u) {
		if method == "GET" {
			return submission{}, badResponse
		}
		return submission{}, resultUnknown
	}
	return s, nil
}

func (l *Library) submission(ctx context.Context, dir string, u author, cmd object) (object, error) {
	id := str(cmd["submissionId"])
	if !submissionID.MatchString(id) {
		return nil, badMetadata
	}
	s, err := l.record(ctx, u, "GET", "/"+id, id, nil)
	if err != nil {
		return nil, err
	}
	if cmd["action"] == "authorWithdraw" {
		reason := str(cmd["reason"])
		if cmd["confirmed"] != true || !text(reason, 2000) {
			return nil, errors.New("workshop_bad_reason")
		}
		// A draft may have been approved since it was displayed. That changes
		// the scope of withdrawal from a single record to the entire release.
		if cmd["status"] != s.Status || cmd["sha256"] != s.Meta.SHA || cmd["updatedAt"] != s.Updated {
			return nil, errors.New("workshop_submission_state")
		}
		if s.Status != "withdrawn" {
			updated, err := l.record(ctx, u, "POST", "/"+id+"/withdraw", id, object{"reason": reason})
			if err != nil {
				return nil, err
			}
			if updated.Status != "withdrawn" || updated.Meta.SHA != s.Meta.SHA {
				return nil, resultUnknown
			}
			s = updated
		}
	}
	return finishPlan(dir, u, s), nil
}
