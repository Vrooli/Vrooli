package catalog

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/repo-contract-go/brandlock"

	"brand-manager/internal/workspace"
)

func TestFailedInspectionIsNeitherHeadlessNorAnEmptySuccess(t *testing.T) {
	dir := t.TempDir()
	seed(t, dir, "")
	write(t, dir, "broken/.vrooli/service.json", []byte("{"))
	write(t, dir, "unreadable/.vrooli/service.json", []byte("{}"))
	write(t, dir, "unreadable/ui/index.html/folder", nil)
	write(t, dir, "headless/.vrooli/service.json", []byte("{}"))
	m := monitor{home: t.TempDir(), dir: dir}
	if err := m.runChecks(t.Context(), time.Now(), Policy{}, []string{"Nightly"}, ""); err != nil {
		t.Fatal(err)
	}
	report := readReport(t, m.file())
	if len(report.Results) != 2 || report.Results["demo"]["icon"].Kind != "w" || report.Results["headless"]["icon"].Kind != "q" || len(report.Unavailable) != 2 {
		t.Fatalf("%+v", report)
	}
	checkHTTPReport(t, dir, report)
}
func checkHTTPReport(t *testing.T, dir string, report checkReport) {
	t.Helper()
	mux := http.NewServeMux()
	register(mux, dir)
	var apps []App
	if err := json.Unmarshal(fetch(t, mux, "/api/v1/catalog").Body.Bytes(), &apps); err != nil || len(apps) != 4 {
		t.Fatalf("incomplete list: %v %v", apps, err)
	}
	for _, app := range apps {
		if app.Unavailable != report.Unavailable[app.Scenario] {
			t.Fatalf("unavailable mismatch: %+v", app)
		}
		if app.Unavailable == "" {
			continue
		}
		if app.Kind != "na" || app.Name == "" || strings.Contains(app.Unavailable, dir) {
			t.Fatalf("unsafe projection: %+v", app)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("GET", "/api/v1/catalog/"+app.Scenario, nil))
		requireCode(t, res, 500, "inspection_failed")
	}
}

func TestCorruptApprovalFailsInspection(t *testing.T) {
	root := seed(t, t.TempDir(), "")
	write(t, root, ".vrooli/service.json", []byte(`{"branding":{"brand":"corrupt"}}`))
	home, err := workspace.Root()
	if err != nil {
		t.Fatal(err)
	}
	write(t, home, "brands/corrupt/brand.json", []byte(`{"ver":1}`))
	write(t, home, "brands/corrupt/versions/1/brand.json", []byte(`{"ver":"one"}`))
	if _, err := Inspect("demo", root, Policy{}); err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("expected approval error, got %v", err)
	}
}

func TestExternalPreviewDoesNotBecomeAReleaseBlockerOrGetReplaced(t *testing.T) {
	for _, tc := range []struct{ title, kind string }{{"A recipe", "q"}, {"", "b"}} {
		root := seed(t, t.TempDir(), `<meta property="og:image" content="https://cdn.example/share.png"><meta property="og:title" content="`+tc.title+`"><meta property="og:description" content="Secret ingredient">`)
		writePNG(t, filepath.Join(root, "ui/public/og-image.png"), 60, 32)
		a, err := Inspect("demo", root, Policy{Stop: true, Outside: []string{"demo"}})
		if err != nil {
			t.Fatal(err)
		}
		if answer := a.Answers["link"]; answer.Kind != tc.kind || answer.Fixable {
			t.Fatalf("wrong external link assessment: %+v", answer)
		}
		plan, _, err := Fix(a, root, []string{"link"}, true)
		if err != nil || len(plan) != 0 {
			t.Fatalf("external link changed: %v %v", plan, err)
		}
	}
}

func TestNameAndLinkPreserveExistingCopy(t *testing.T) {
	root := seed(t, t.TempDir(), `<title>Milk &amp; Honey | Recipes</title><link rel="manifest" href="site.webmanifest"><meta property="og:title" content="Our favorites"><meta name="twitter:image" content="https://cdn.example/image.png">`)
	write(t, root, "ui/public/site.webmanifest", []byte(`{"short_name":"Book"}`))
	writePNG(t, filepath.Join(root, "ui/public/og-image.png"), 60, 32)
	a, err := Inspect("demo", root, Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if a.Answers["name"].FilePath != "ui/public/site.webmanifest" {
		t.Fatalf("wrong finding: %+v", a.Answers["name"])
	}
	if _, _, err := Fix(a, root, nil, true); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(root, "ui/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Milk &amp; Honey | Recipes", "Our favorites", "https://cdn.example/image.png"} {
		if !bytes.Contains(body, []byte(want)) {
			t.Fatalf("lost %q: %s", want, body)
		}
	}
}

func requireCode(t *testing.T, res *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var detail struct{ Code, Message string }
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil || res.Code != status || detail.Code != code || detail.Message == "" {
		t.Fatalf("want %d %s, got %d %s", status, code, res.Code, res.Body)
	}
}

func TestFixRejectsInvalidRequestsAndStaleReview(t *testing.T) {
	dir := t.TempDir()
	root := seed(t, dir, `<title>Initial</title>`)
	mux := http.NewServeMux()
	register(mux, dir)
	post := func(body string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("POST", "/api/v1/catalog/demo/fix", strings.NewReader(body)))
		return res
	}
	for _, body := range []string{"null", `{"apply":true,"rule":"name"}`, `{"apply":true}{}`} {
		requireCode(t, post(body), 400, "invalid_request")
	}
	requireCode(t, post(`{"rules":["made-up","name"],"apply":true}`), 400, "unknown_rule")
	var preview struct{ Revision string }
	res := post(`{"rules":["name"]}`)
	if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil || preview.Revision == "" {
		t.Fatal(res.Body)
	}
	updated := []byte("<head><title>Someone else's change</title></head>")
	write(t, root, "ui/index.html", updated)
	requireCode(t, post(`{"rules":["name"],"apply":true,"revision":"`+preview.Revision+`"}`), 409, "preview_changed")
	body, err := os.ReadFile(filepath.Join(root, "ui/index.html"))
	if err != nil || !bytes.Equal(body, updated) {
		t.Fatalf("stale preview overwrote %s, %v", body, err)
	}
}

func TestFixRefusesNewBrandLockAfterInspection(t *testing.T) {
	root := seed(t, t.TempDir(), "")
	app, err := Inspect("demo", root, Policy{})
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, brandlock.Path, []byte("{}"))
	if _, _, err := Fix(app, root, []string{"name"}, true); err != ErrChanged {
		t.Fatalf("want conflict, got %v", err)
	}
	app, err = Inspect("demo", root, Policy{})
	if err != nil || app.Answers["name"].Fixable {
		t.Fatalf("dangling receipt must prevent edits, got %v %v", app, err)
	}
}

func TestPerThemeIconsAndLinkImageMatchTheDeployedFiles(t *testing.T) {
	dir := t.TempDir()
	root := seed(t, dir, `<link rel="icon" href="sun.svg" data-dark-icon="moon.svg"><meta property="og:image" content="card.svg"><meta property="og:title" content="My recipes">`)
	files := map[string]string{
		"sun.svg":  `<svg><rect fill="#222" width="16" height="16"/></svg>`,
		"moon.svg": `<svg><rect fill="#eee" width="16" height="16"/></svg>`,
		"card.svg": `<svg><rect fill="#678" width="600" height="315"/></svg>`,
	}
	for filename, art := range files {
		write(t, root, "ui/public/"+filename, []byte(art))
	}
	mux := http.NewServeMux()
	register(mux, dir)
	var app App
	if err := json.Unmarshal(fetch(t, mux, "/api/v1/catalog/demo").Body.Bytes(), &app); err != nil {
		t.Fatal(err)
	}
	if app.LinkPreview == nil || !app.LinkPreview.Linked || app.LinkPreview.Title != "My recipes" || !app.Answers["link"].Fixable {
		t.Fatalf("incomplete link preview %+v", app)
	}
	for filename, url := range map[string]string{"sun.svg": app.TabVariants["light"], "moon.svg": app.TabVariants["dark"], "card.svg": app.LinkPreview.Image} {
		if url == "" || fetch(t, mux, url).Body.String() != files[filename] {
			t.Errorf("expected %s at %q", filename, url)
		}
	}
}

func TestVerificationRejectsPinFromDifferentServiceSnapshot(t *testing.T) {
	dir := seed(t, t.TempDir(), "")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	prior := App{Brand: "earlier", Version: 3, service: read(root, ".vrooli/service.json")}
	write(t, dir, ".vrooli/service.json", []byte(`{"service":{"name":"renamed"}}`))
	if err := prior.checkVersion(root); err == nil || prior.VerifiedLock {
		t.Fatalf("trusted a different pin: %v, %v", prior, err)
	}
}

func TestRepairInputNeverWidensAnInvalidRuleFilter(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"apply":true,"rule":["name"]}`, 400},
		{`{"apply":true}{}`, 400},
		{"null", 400},
		{`{"apply":true}` + strings.Repeat(" ", 8192), 413},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		r.ContentLength = -1
		w := httptest.NewRecorder()
		if _, ok := readFix(w, r); ok || w.Code != tc.status {
			t.Fatalf("unexpected %d %s", w.Code, w.Body)
		}
	}
}
