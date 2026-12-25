package desktop

import (
	_ "embed"
	"errors"
	"net/url"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// A v1 profile with workspace history limit 16, dark theme, font size 16
// and folded replies. The test imports only the workspace preference.
//
//go:embed testdata/profile.dshgo
var savedProfile string

func TestProfileReviewEngine(t *testing.T) {
	base, secret := testengine.Start(t)
	s := New(func(string, any) {})
	defer s.ServiceShutdown()
	ctx := t.Context()
	connect := func() {
		t.Helper()
		if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(secret)); err != nil {
			t.Fatal(err)
		}
	}
	preview := func() (*ProfilePreview, string) {
		t.Helper()
		p, err := s.PreviewProfile(ctx, savedProfile)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range p.Changes {
			if item.Namespace == "ui-workspace" {
				return p, item.ID
			}
		}
		return p, ""
	}
	stale := func(p *ProfilePreview, row string) {
		t.Helper()
		if _, err := s.ApplyProfile(ctx, p.ID, []string{row}); !errors.Is(err, errProfileStale) {
			t.Fatal("unexpected stale preview result", err)
		}
	}
	connect()
	first, row := preview()
	if row == "" {
		t.Fatal("missing preference")
	}
	s.Disconnect()
	connect()
	stale(first, row)
	second, row := preview()
	latest, choice := preview()
	stale(second, row)
	result, err := s.ApplyProfile(ctx, latest.ID, []string{choice})
	if err != nil || len(result) != 1 || result[0].Namespace != "ui-workspace" || result[0].Status != "applied" {
		t.Fatal("workspace selection", result, err)
	}
	stale(latest, choice)
	after, row := preview()
	if row != "" || len(after.Changes) != len(latest.Changes)-1 {
		t.Fatal("unselected preferences changed or selected value not persisted")
	}
}
