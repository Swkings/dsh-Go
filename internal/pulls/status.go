package pulls

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

type Status struct {
	Repo      string  `json:"repo"`
	Number    int     `json:"number"`
	Title     string  `json:"title"`
	State     string  `json:"state"`
	Head      string  `json:"head"`
	Base      string  `json:"base"`
	Checks    []Check `json:"checks,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
	Review    string  `json:"review,omitempty"`
	Merge     string  `json:"merge,omitempty"`
}

type Check struct {
	Name    string `json:"name"`
	Outcome string `json:"outcome"`
	URL     string `json:"url,omitempty"`
}

type review struct {
	User struct {
		ID    int64
		Login string
	}
	State string
}

func decision(reviews []review, requested bool) string {
	latest := map[string]string{}
	for _, r := range reviews {
		who := r.User.Login
		if r.User.ID != 0 {
			who = "#" + strconv.FormatInt(r.User.ID, 10)
		}
		if who == "" {
			continue
		}
		switch r.State {
		case "APPROVED", "CHANGES_REQUESTED", "DISMISSED":
			latest[who] = r.State
		}
	}
	result := "none"
	if requested {
		result = "required"
	}
	for _, state := range latest {
		switch state {
		case "CHANGES_REQUESTED":
			return "changes"
		case "APPROVED":
			result = "approved"
		}
	}
	return result
}

func outcome(state, conclusion string) string {
	if state != "completed" {
		return "running"
	}
	switch conclusion {
	case "success":
		return "passed"
	case "skipped", "neutral":
		return "skipped"
	case "cancelled":
		return "cancelled"
	case "failure", "timed_out", "action_required", "startup_failure":
		return "failed"
	}
	return "running"
}

func safe(text string) string {
	if privacy.Sensitive(text) {
		return "••••••"
	}
	return text
}

var commitID = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

func (q *lookup) status(p pull) (*Status, error) {
	if p.Head.Ref == "" || p.Base.Ref == "" || (p.State != "closed" && p.State != "open") {
		return nil, unavailable
	}
	s := &Status{Repo: p.repo, Number: p.Number, Title: safe(p.Title), Head: safe(p.Head.Ref), Base: safe(p.Base.Ref), State: p.State}
	if p.Merged != nil {
		s.State = "merged"
	}
	if s.State != "open" {
		return s, nil
	}
	if p.Draft {
		s.State = "draft"
	}
	if !commitID.MatchString(p.Head.SHA) {
		return nil, unavailable
	}
	var runs struct {
		Total  int `json:"total_count"`
		Checks []struct {
			Name, Status, Conclusion string
			HTML                     string `json:"html_url"`
			Details                  string `json:"details_url"`
		} `json:"check_runs"`
	}
	var combined struct {
		Statuses []struct {
			Context, State string
			Target         string `json:"target_url"`
		}
	}
	var reviews []review
	commit := "/commits/" + p.Head.SHA
	if err := q.get(p.repo, commit+"/check-runs?per_page=100", &runs); err != nil {
		return nil, err
	}
	if err := q.get(p.repo, commit+"/status?per_page=100", &combined); err != nil {
		return nil, err
	}
	if err := q.get(p.repo, p.route()+"/reviews?per_page=100", &reviews); err != nil {
		return nil, err
	}
	s.Truncated = runs.Total > len(runs.Checks)
	for _, r := range runs.Checks {
		s.Checks = append(s.Checks, Check{safe(r.Name), outcome(r.Status, r.Conclusion), cmp.Or(link(r.HTML), link(r.Details))})
	}
	for _, r := range combined.Statuses {
		state := "running"
		switch r.State {
		case "success":
			state = "passed"
		case "failure", "error":
			state = "failed"
		}
		s.Checks = append(s.Checks, Check{safe(r.Context), state, link(r.Target)})
	}
	rank := []string{"failed", "running", "cancelled", "passed", "skipped"}
	slices.SortStableFunc(s.Checks, func(a, b Check) int {
		if a.Outcome == b.Outcome {
			return strings.Compare(a.Name, b.Name)
		}
		return slices.Index(rank, a.Outcome) - slices.Index(rank, b.Outcome)
	})
	s.Review = decision(reviews, len(p.Reviewers)+len(p.Teams) > 0)
	switch p.Mergeable {
	case "clean", "has_hooks", "unstable":
		s.Merge = "ready"
	case "dirty":
		s.Merge = "conflicts"
	case "blocked", "behind":
		s.Merge = p.Mergeable
	default:
		s.Merge = "unknown"
	}
	return s, nil
}
