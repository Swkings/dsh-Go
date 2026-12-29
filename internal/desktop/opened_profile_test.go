package desktop

import (
	"encoding/json"
	"errors"
	"net/url"
	"testing"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func openedSettings(t *testing.T) (*mobile.OpenedFile, chan struct{}) {
	t.Helper()
	_, profile, err := share.DecodeDocument([]byte(savedProfile))
	if err != nil || profile == nil {
		t.Fatal("saved profile", err)
	}
	revoke := make(chan struct{})
	return &mobile.OpenedFile{Profile: profile, Revoked: revoke}, revoke
}

func TestOpenedProfileOffline(t *testing.T) {
	var s Service
	file, _ := openedSettings(t)
	if v, err := s.holdOpenedProfile("a", s.connectionGeneration, file); v != nil || !errors.Is(err, errDisconnected) || s.openedProfile != nil {
		t.Fatal("queued offline import", err)
	}
	if _, err := s.PreviewOpenedProfile(t.Context(), "a"); !errors.Is(err, errProfileStale) {
		t.Fatal(err)
	}
}

func TestOpenedProfileReviewEngine(t *testing.T) {
	base, secret := testengine.Start(t)
	s := New(func(string, any) {})
	defer s.ServiceShutdown()
	ctx := t.Context()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(secret)); err != nil {
		t.Fatal(err)
	}
	open := func(id string) chan struct{} {
		t.Helper()
		file, revoke := openedSettings(t)
		if _, err := s.holdOpenedProfile(id, s.connectionGeneration-1, file); !errors.Is(err, errProfileStale) {
			t.Fatal("stale connection accepted", err)
		}
		v, err := s.holdOpenedProfile(id, s.connectionGeneration, file)
		out, _ := json.Marshal(v)
		if err != nil || string(out) != `{"profile":true}` {
			t.Fatal("profile data exposed before preview", err)
		}
		return revoke
	}
	preview := func(id string) (string, string) {
		t.Helper()
		p, err := s.PreviewOpenedProfile(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range p.Changes {
			if item.Namespace == "ui-workspace" {
				return p.ID, item.ID
			}
		}
		t.Fatal("workspace already changed")
		return "", ""
	}
	open("cancel")
	if s.profile != nil {
		t.Fatal("automatic preview")
	}
	if _, err := s.PreviewOpenedProfile(ctx, "wrong"); !errors.Is(err, errProfileStale) {
		t.Fatal("forged offer", err)
	}
	plan, field := preview("cancel")
	s.DiscardOpenedProfile("cancel")
	if _, err := s.ApplyProfile(ctx, plan, []string{field}); !errors.Is(err, errProfileStale) {
		t.Fatal("cancelled preview accepted", err)
	}
	revoke := open("before")
	plan, field = preview("before")
	close(revoke)
	if _, err := s.ApplyProfile(ctx, plan, []string{field}); !errors.Is(err, errProfileStale) {
		t.Fatal("replaced preview accepted", err)
	}
	open("selected")
	s.DiscardOpenedProfile("before")
	plan, field = preview("selected")
	result, err := s.ApplyProfile(ctx, plan, []string{field})
	if err != nil || len(result) != 1 || result[0].Status != "applied" {
		t.Fatal("chosen setting not verified", err)
	}
	next, err := s.PreviewProfile(ctx, savedProfile)
	if err != nil || len(next.Changes) == 0 {
		t.Fatal("unselected settings lost", err)
	}
	for _, item := range next.Changes {
		if item.Namespace == "ui-workspace" {
			t.Fatal("selection not persisted")
		}
	}
	s.Disconnect()
	if _, err := s.PreviewOpenedProfile(ctx, "selected"); !errors.Is(err, errProfileStale) {
		t.Fatal("reused a different connection", err)
	}
}
