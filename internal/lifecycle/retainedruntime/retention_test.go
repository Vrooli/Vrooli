package retainedruntime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCaptureReclaimsOnlyAbandonedOwnedStages(t *testing.T) {
	s, spec := fixture(t)
	scope, _ := s.scope(spec.Scenario, spec.Variant)
	stage := filepath.Join(scope, stagePrefix+"1234")
	put(t, filepath.Join(stage, "runtime/bin/api"), "unfinished", 0600)
	if err := os.Chmod(filepath.Join(stage, "runtime/bin"), 0500); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(scope, ".capture-1234", "runtime/other")
	put(t, other, "legacy", 0600)
	if err := os.Symlink(filepath.Dir(other), filepath.Join(stage, "runtime/link")); err != nil {
		t.Fatal(err)
	}
	unlock, err := captureLock(scope, false)
	if err != nil {
		t.Fatal(err)
	}
	capture(t, s, spec)
	unlock()
	if _, err := os.Stat(stage); err != nil {
		t.Fatal("active stage removed", err)
	}
	capture(t, s, spec)
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatal("orphan remained", err)
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "legacy" {
		t.Fatal("legacy stage or link target modified")
	}
}

func TestRetentionRequiresPinsAndProtectsReferences(t *testing.T) {
	s, spec := fixture(t)
	scope, _ := s.scope(spec.Scenario, spec.Variant)
	var releases []Release
	for i := range 12 {
		spec.BuildIdentity = fmt.Sprint(i)
		r := capture(t, s, spec)
		age := time.Now().Add(time.Duration(i-30) * 24 * time.Hour)
		if i >= 8 {
			age = time.Now().Add(time.Duration(i-12) * time.Hour)
		}
		if err := os.Chtimes(filepath.Dir(r.RuntimeDir), age, age); err != nil {
			t.Fatal(err)
		}
		releases = append(releases, r)
	}
	id := func(i int) string { return releases[i].ID }
	for i := range 2 {
		prev := ""
		if i == 1 {
			prev = id(0)
		}
		if _, err := s.Select(t.Context(), spec.Scenario, spec.Variant, id(i), prev, "op"); err != nil {
			t.Fatal(err)
		}
	}
	policy := filepath.Join(scope, "retention.json")
	refs := func() ([]string, error) { return []string{id(2)}, nil }
	apply := func() error { return s.RetainAfterCapture(t.Context(), releases[11], refs) }
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	put(t, policy, `{"version":1,"keep_latest":3}`, 0600)
	if err := apply(); err == nil {
		t.Fatal("accepted absent pins")
	}
	put(t, policy, fmt.Sprintf(`{"version":1,"keep_latest":3,"external_pins":[%q]}`, id(3)), 0600)
	unavailable := errors.New("registry unavailable")
	if err := s.RetainAfterCapture(t.Context(), releases[11], func() ([]string, error) { return nil, unavailable }); !errors.Is(err, unavailable) {
		t.Fatal(err)
	}
	unlock, err := captureLock(scope, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	unlock()
	for _, r := range releases {
		if _, err := os.Stat(r.RuntimeDir); err != nil {
			t.Fatal("unsafe expiration", err)
		}
	}
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	for i, r := range releases {
		_, err := os.Stat(r.RuntimeDir)
		if i == 4 || i == 5 {
			if !os.IsNotExist(err) {
				t.Fatal("expired release remained", i)
			}
		} else if err != nil {
			t.Fatal("unexpected expiration", i)
		}
	}
	// A duplicate publication must renew the grace period.
	spec.BuildIdentity = "6"
	capture(t, s, spec)
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(releases[6].RuntimeDir); err != nil {
		t.Fatal("recapture expired", err)
	}
	if _, err := os.Stat(releases[7].RuntimeDir); !os.IsNotExist(err) {
		t.Fatal("backlog did not drain")
	}
}

func TestRetentionKeepsLatestAndRechecksPolicy(t *testing.T) {
	s, spec := fixture(t)
	scope, _ := s.scope(spec.Scenario, spec.Variant)
	var releases []Release
	for i := range 4 {
		spec.BuildIdentity = fmt.Sprint(i)
		r := capture(t, s, spec)
		age := time.Now().Add(time.Duration(i-20) * 24 * time.Hour)
		if err := os.Chtimes(filepath.Dir(r.RuntimeDir), age, age); err != nil {
			t.Fatal(err)
		}
		releases = append(releases, r)
	}
	policy := filepath.Join(scope, "retention.json")
	put(t, policy, `{"version":1,"keep_latest":3,"external_pins":[]}`, 0600)
	if err := s.RetainAfterCapture(t.Context(), releases[3], func() ([]string, error) {
		put(t, policy, fmt.Sprintf(`{"version":1,"keep_latest":3,"external_pins":[%q]}`, releases[0].ID), 0600)
		return nil, nil
	}); err == nil {
		t.Fatal("retention ignored changed policy")
	}
	if err := s.RetainAfterCapture(t.Context(), releases[3], func() ([]string, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	for _, r := range releases {
		if _, err := os.Stat(r.RuntimeDir); err != nil {
			t.Fatal("pin or latest removed", err)
		}
	}
}
