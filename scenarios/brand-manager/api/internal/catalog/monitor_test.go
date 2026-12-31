package catalog

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestAutomaticChecks(t *testing.T) {
	m := monitor{dir: t.TempDir(), home: t.TempDir()}
	app := seed(t, m.dir, `<link rel="icon" href="art.svg">`)
	now := time.Date(2026, 12, 30, 2, 58, 0, 0, time.UTC)
	policy := Policy{Stop: true, Outside: []string{"demo"}, Nightly: true, OnChange: true, OnApproval: true}
	tick := func(reason string) checkReport {
		t.Helper()
		now = now.Add(time.Minute)
		if e := m.tick(context.Background(), now, policy); e != nil {
			t.Fatal(e)
		}
		r := readReport(t, m.file())
		if reason != "" {
			if !r.At.Equal(now) || len(r.Reasons) != 1 || r.Reasons[0] != reason {
				t.Fatalf("want %q, got %+v", reason, r)
			}
		} else if r.At.Equal(now) {
			t.Fatal("unexpected automatic run", r)
		}
		return r
	}
	tick("")
	if r := tick("Nightly"); r.Blockers != 1 || r.Results["demo"]["icon"].Kind != "b" {
		t.Fatalf("missing broken icon: %+v", r)
	}
	tick("")
	write(t, app, "ui/public/art.svg", []byte(`<svg><rect fill="#4e8389" width="16" height="16"/></svg>`))
	if r := tick("App changed"); r.Results["demo"]["icon"].Kind != "" {
		t.Fatalf("icon repair missing: %+v", r)
	}
	write(t, m.home, "brands/foo/brand.json", []byte(`{"ver":0}`))
	tick("")
	write(t, m.home, "brands/foo/versions/1/brand.json", []byte(`{"ver":1}`))
	tick("Version approved")
	// A restart later the same day must not duplicate the nightly check.
	m = monitor{dir: m.dir, home: m.home}
	tick("")
	policy.OnApproval = false
	policy.OnChange = false
	policy.Nightly = false
	write(t, m.home, "brands/foo/versions/2/brand.json", []byte(`{"ver":2}`))
	write(t, app, "ui/index.html", []byte("<head></head>"))
	now = now.Add(24 * time.Hour)
	tick("")
	policy.Nightly = true
	tick("Nightly")
}

func TestMonitorStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := t.TempDir()
	seed(t, dir, "")
	if _, e := appFiles(ctx, dir); e == nil {
		t.Fatal("file monitor ignored cancellation")
	}
}

func readReport(t *testing.T, path string) checkReport {
	t.Helper()
	var r checkReport
	b, e := os.ReadFile(path)
	if e == nil {
		if e = json.Unmarshal(b, &r); e != nil {
			t.Fatal(e)
		}
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	return r
}
