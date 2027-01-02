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

	"brand-manager/internal/workspace"
	"github.com/vrooli/api-core/storage/storagetest"
	"github.com/vrooli/repo-contract-go/brandlock"
)

func TestMain(m *testing.M) { os.Exit(storagetest.RunWithIsolatedStorage(m)) }

func write(t *testing.T, root, rel string, body []byte) {
	t.Helper()
	name := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, body, 0644); err != nil {
		t.Fatal(err)
	}
}

func seed(t *testing.T, dir, body string) string {
	t.Helper()
	root := filepath.Join(dir, "demo")
	write(t, root, ".vrooli/service.json", []byte(`{"service":{"name":"demo","displayName":"Milk & Honey","description":"A recipe book"}}`))
	write(t, root, "ui/index.html", []byte("<html><head>"+body+"</head><body>hello</body></html>"))
	return root
}

func TestServesEveryAdvertisedImage(t *testing.T) {
	dir := t.TempDir()
	root := seed(t, dir, `<link rel='icon' href='/public/tab.svg?x=2'><link rel='apple-touch-icon' href='public/phone.png'>`)
	write(t, root, "ui/public/public/tab.svg", []byte(`<svg><path fill="#fff" d="M0 0h15v15z"/></svg>`))
	writePNG(t, filepath.Join(root, "ui/public/public/phone.png"), 180, 180)
	mux := http.NewServeMux()
	register(mux, dir)
	list := fetch(t, mux, "/api/v1/catalog")
	var apps []App
	if err := json.Unmarshal(list.Body.Bytes(), &apps); err != nil || len(apps) != 1 {
		t.Fatalf("catalog %s, %v", list.Body, err)
	}
	a := apps[0]
	if a.Kind != "own" || a.Answers["tab"].Kind != "w" {
		t.Fatal(a)
	}
	for url, want := range map[string]string{a.Icon: "image/png", a.Tab: "image/svg+xml"} {
		res := fetch(t, mux, url)
		if res.Header().Get("Content-Type") != want || res.Body.Len() == 0 {
			t.Fatalf("%s invalid response", url)
		}
	}
}

func fetch(t *testing.T, mux *http.ServeMux, url string) *httptest.ResponseRecorder {
	t.Helper()
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest("GET", url, nil))
	if res.Code != 200 {
		t.Fatalf("%s returned %d: %s", url, res.Code, res.Body)
	}
	return res
}

func TestMetadataPreviewApplyAndRepeat(t *testing.T) {
	dir := t.TempDir()
	root := seed(t, dir, `<title>Old</title><link href="manifest.json" rel="manifest"><meta name="application-name" content="wrong"><!-- <link rel="icon" href="ghost.svg"> -->`)
	write(t, root, "ui/public/manifest.json", []byte(`{"name":"old","short_name":"demo","display":"standalone"}`))
	writePNG(t, filepath.Join(root, "ui/public/public/og-image.png"), 600, 315)
	mux := http.NewServeMux()
	register(mux, dir)
	for i, request := range []string{`{"apply":false}`, `{"apply":true}`, `{"apply":true}`} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("POST", "/api/v1/catalog/demo/fix", strings.NewReader(request)))
		var result struct {
			App        App
			Candidates []Candidate
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != 200 {
			t.Fatalf("fix: %s, %v", res.Body, err)
		}
		if i < 2 && len(result.Candidates) != 3 || i == 2 && len(result.Candidates) != 0 {
			t.Fatalf("run %d candidates %v", i, result.Candidates)
		}
		checkMetadata(t, root, i, result.App)
	}
}

func TestInvalidIconAndReleasePolicy(t *testing.T) {
	for _, href := range []string{"data:,", "ghost.png", "../secret.svg", "evil.svg", "//bad.example/icon.png"} {
		t.Run(href, func(t *testing.T) {
			root := seed(t, t.TempDir(), `<link rel="icon" href="`+href+`">`)
			write(t, root, "ui/public/evil.svg", []byte(`<svg><script>alert(1)</script></svg>`))
			write(t, root, "ui/secret.svg", []byte(`<svg/>`))
			p := Policy{Stop: true, Outside: []string{"demo"}, M: map[string]string{"name": "off"}, Muted: map[string]string{"demo|link": "private"}}
			a, e := Inspect("demo", root, p)
			if e != nil || a.Icon != "" || a.Answers["icon"].Kind != "b" || a.Answers["name"].Kind != "w" || a.Answers["link"].Kind != "q" {
				t.Fatalf("unexpected answers %+v, %v", a, e)
			}
			p.Stop = false
			if p.Blocks("demo", "icon") {
				t.Fatal("stop disabled")
			}
			p.Stop = true
			p.M["icon"] = "all"
			if p.Blocks("private", "icon") {
				t.Fatal("a private app may never block")
			}
		})
	}
}

func TestLiveVersionComparedToApprovalAndFileHashes(t *testing.T) {
	home, e := workspace.Root()
	if e != nil {
		t.Fatal(e)
	}
	write(t, home, "brands/demo/brand.json", []byte(`{"ver":8}`))
	write(t, home, "brands/demo/versions/8/brand.json", []byte(`{"ver":8,"apps":["demo"]}`))
	root := seed(t, t.TempDir(), `<link rel="manifest" href="manifest.json">`)
	write(t, root, ".vrooli/service.json", []byte(`{"branding":{"brand":"old-slug"}}`))
	write(t, root, "ui/public/manifest.json", []byte(`{"_brand":{"slug":"old-slug","version":5}}`))
	check := func(kind string, verified bool) {
		a, e := Inspect("demo", root, Policy{})
		if e != nil || a.Answers["ver"].Kind != kind || a.VerifiedLock != verified {
			t.Fatalf("expected %q: %+v %v", kind, a, e)
		}
	}
	check("w", false)
	write(t, root, ".vrooli/service.json", []byte(`{"branding":{"brand":"demo","version":8}}`))
	files := map[string][]byte{"ui/public/art.png": []byte("approved")}
	write(t, root, "ui/public/art.png", files["ui/public/art.png"])
	b, e := json.Marshal(brandlock.New("demo", 8, files))
	if e != nil {
		t.Fatal(e)
	}
	write(t, root, brandlock.Path, b)
	check("", true)
	write(t, root, "ui/public/art.png", []byte("changed"))
	check("w", false)
}

func TestRepositoryImages(t *testing.T) {
	mux := http.NewServeMux()
	t.Cleanup(Register(mux))
	res := fetch(t, mux, "/api/v1/catalog")
	var apps []App
	if err := json.Unmarshal(res.Body.Bytes(), &apps); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, a := range apps {
		for _, u := range []string{a.Icon, a.Tab} {
			if u == "" {
				continue
			}
			img := fetch(t, mux, u)
			if !strings.HasPrefix(img.Header().Get("Content-Type"), "image/") || img.Body.Len() == 0 {
				t.Fatalf("%s is not an image", u)
			}
			count++
		}
	}
	if count == 0 {
		t.Fatal("no repository images found")
	}
	t.Logf("%d apps, %d nonempty image responses", len(apps), count)
}

func TestInspectSVGRejectsComplexOrNonStandaloneDocuments(t *testing.T) {
	for _, body := range []string{
		"<!DOCTYPE svg><svg/>",
		"<svg/><svg/>",
		"<svg>" + strings.Repeat("<g>", 129) + strings.Repeat("</g>", 129) + "</svg>",
		"<svg><image href=\"https://example.com/file\"/></svg>",
	} {
		if _, ok := inspectSVG([]byte(body)); ok {
			t.Fatalf("accepted invalid SVG: %.60s", body)
		}
	}
	if _, ok := inspectSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><g><path fill="#123456"/></g></svg>`)); !ok {
		t.Fatal("rejected a valid standalone mark")
	}
}

func checkMetadata(t *testing.T, root string, i int, a App) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, "ui/index.html"))
	if err != nil || bytes.Contains(body, []byte("Milk &amp; Honey")) != (i > 0) {
		t.Fatalf("run %d: %s, %v", i, body, err)
	}

	if a.Kind != "missing" || (a.Answers["name"].Kind == "") != (i > 0) || (a.Answers["link"].Kind == "") != (i > 0) {
		t.Fatalf("run %d: %+v", i, a)
	}
}

func TestRejectUnsafeSVG(t *testing.T) {
	for _, doc := range []string{
		"<!DOCTYPE svg><svg/>",
		"<svg/><svg/>",
		"<svg><foreignObject/></svg>",
		"<svg><image href='https://example.com/image.png'/></svg>",
		"<svg><path onload='test()'/></svg>",
		"<svg>" + strings.Repeat("<g>", 128) + strings.Repeat("</g>", 128) + "</svg>",
		"<svg>" + strings.Repeat("<g/>", 100000) + "</svg>",
	} {
		if _, ok := inspectSVG([]byte(doc)); ok {
			t.Errorf("accepted unsafe artwork: %.50s", doc)
		}
	}
}
