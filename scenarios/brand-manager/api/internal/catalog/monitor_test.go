package catalog

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestLastReportSurfacesMonitorFailureUntilRecovery(t *testing.T) {
	m := monitor{home: t.TempDir(), dir: filepath.Join(t.TempDir(), "absent")}
	now := time.Date(2026, 12, 30, 4, 0, 0, 0, time.UTC)
	if err := m.save(checkReport{At: now.AddDate(0, 0, -1), Results: map[string]map[string]Answer{}}); err != nil {
		t.Fatal(err)
	}
	latest := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.latest(w, httptest.NewRequest("GET", "/api/v1/checks/latest", nil))
		return w
	}
	if err := m.sample(t.Context(), now); err == nil {
		t.Fatal("expected unreadable catalog")
	}
	requireCode(t, latest(), 503, "monitor_unavailable")
	seed(t, m.dir, "")
	if err := m.sample(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	var report checkReport
	res := latest()
	if err := json.Unmarshal(res.Body.Bytes(), &report); err != nil || res.Code != 200 || !report.At.Equal(now) || report.Results["demo"] == nil {
		t.Fatalf("missing recovered report: %v %s", err, res.Body)
	}
	if err := os.WriteFile(m.file(), []byte("null"), 0644); err != nil {
		t.Fatal(err)
	}
	requireCode(t, latest(), 500, "checks_unavailable")
}

func TestMonitorDetectsRepairedManifestIconWithoutAnHTMLEdit(t *testing.T) {
	m := monitor{dir: t.TempDir(), home: t.TempDir()}
	app := seed(t, m.dir, `<link rel="icon" href="tab.png"><link rel="manifest" href="mobile/site.webmanifest">`)
	writePNG(t, filepath.Join(app, "ui/public/tab.png"), 32, 32)
	write(t, app, "ui/public/mobile/site.webmanifest", []byte(`{"icons":[{"src":"./app.png?v=3"}]}`))
	writePNG(t, filepath.Join(app, "ui/public/app.png"), 48, 48)
	current, err := Inspect("demo", app, Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if answer := current.Answers["icon"]; answer.Kind != "w" || answer.FilePath != "ui/public/mobile/app.png" {
		t.Fatalf("wrong manifest evidence: %+v", answer)
	}
	now := time.Now()
	policy := Policy{OnChange: true, OnApproval: true}
	if err = m.tick(t.Context(), now, policy); err != nil {
		t.Fatal(err)
	}
	write(t, m.home, "brands/demo/versions/.pending/brand.json", []byte("{}"))
	if err = m.tick(t.Context(), now.Add(time.Minute), policy); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(m.file()); !os.IsNotExist(err) {
		t.Fatal("staging mistaken for approval")
	}
	writePNG(t, filepath.Join(app, "ui/public/mobile/app.png"), 48, 48)
	if err = m.tick(t.Context(), now.Add(2*time.Minute), policy); err != nil {
		t.Fatal(err)
	}
	report := readReport(t, m.file())
	if len(report.Reasons) != 1 || report.Reasons[0] != "App changed" || report.Results["demo"]["icon"].Kind != "" {
		t.Fatalf("repair not recognized: %+v", report)
	}
}
