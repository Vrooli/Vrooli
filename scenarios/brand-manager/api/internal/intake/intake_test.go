package intake

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
)

func TestReadWebsite(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)
	before := client.Transport
	t.Cleanup(func() { client.Transport = before })
	client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.String() {
		case "https://catalog.example/":
			body = `<!doctype html><html><head>
 <title>A page</title><meta property="og:site_name" content="Café &amp; Tea">
 <meta name="description" content="Coffee at home">
 <meta name="theme-color" content="#ab00ff">
 <style>p {font-family: 'Accent',sans-serif}</style>
 <link rel="icon" href="https://localhost:4000/fail">
 <link rel="apple-touch-icon" href="/icon.png">
 </head></html>`
		case "https://catalog.example/icon.png":
			body = "\x89PNG\r\n\x1a\n"
		default:
			t.Fatalf("unexpected request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/intake/site", strings.NewReader(`{"url":"catalog.example/"}`)))
	var p site
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Name != "Café & Tea" || p.Line != "Coffee at home" || p.Theme != "#ab00ff" || p.Font != "Accent" || !strings.HasPrefix(p.Logo, "data:image/png;base64,") {
		t.Fatal(w.Body.String())
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestOnlyPublicHTTPS(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "10.0.0.1", "169.254.169.254", "fd00::1", "100.64.0.1", "192.0.2.1", "64:ff9b::a00:1", "2002:7f00:1::"} {
		if publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("accepted %s", address)
		}
	}
	if !publicAddress(netip.MustParseAddr("8.8.8.8")) {
		t.Error("rejected public IPv4")
	}
	for _, raw := range []string{"https://user:pass@example.com", "http://example.com", "https://example.com:8080", "file:///etc/passwd"} {
		u, _ := url.Parse(raw)
		if allowed(u) {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, _, err := readURL(context.Background(), &url.URL{Scheme: "https", Host: "127.0.0.1"}, 10); err == nil {
		t.Error("loopback request succeeded")
	}
}

func TestKnownNameLeadAndOptOut(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)
	for _, tc := range []struct {
		body  string
		count int
	}{
		{`{"SkipWatchlist":true,"name":"Mi-Zar","US":true}`, 1},
		{`{"SkipWatchlist":true,"name":"Mizar","US":false}`, 0},
		{`{"SkipWatchlist":true,"name":"Mizar Foxtrot","US":true}`, 0},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/intake/name", strings.NewReader(tc.body)))
		var rows []check
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != tc.count || tc.count > 0 && (rows[0].State != "w" || !strings.Contains(rows[0].Result, "2026-12-24")) {
			t.Fatal(w.Body.String())
		}
	}
}

func TestPortableArchive(t *testing.T) {
	root := fstest.MapFS{
		"settings.json":                  {Data: []byte("{}")},
		"brands/a/brand.json":            {Data: []byte("{}")},
		"brands/a/versions/1/brand.json": {Data: []byte("{}")},
		"assets/icon.png":                {Data: []byte("123")},
		"assets/link":                    {Mode: fs.ModeSymlink},
		"studies.json":                   {Data: []byte("{}")},
		"studies/sample/info":            {Data: []byte("test")},
		"brands/a/.partial":              {Data: []byte("no")},
		"index.db":                       {Data: []byte("no")},
		"unrelated/private":              {Data: []byte("no")},
	}
	var buffer bytes.Buffer
	z := zip.NewWriter(&buffer)
	info := storageInfo{Folders: map[string]int64{}}
	if err := collect(root, &info, z); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if info.Bytes != 15 || info.Folders["brands"] != 4 {
		t.Fatal(info)
	}
	result, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil || len(result.File) != 6 {
		t.Fatalf("archive incorrect %v", err)
	}
	for _, file := range result.File {
		data, err := fs.ReadFile(result, file.Name)
		if err != nil || !bytes.Equal(data, root[file.Name].Data) {
			t.Errorf("bad archive entry %s", file.Name)
		}
	}
}

func TestWatchlist(t *testing.T) {
	findings := []finding{{"Café Velo", "A nearby cycle shop"}, {"Other", "Separate mark"}}
	rows := matches("CAFÉ-VELO", "Names to watch", "", findings)
	if len(rows) != 1 || rows[0].Result != "A nearby cycle shop" {
		t.Fatal(rows)
	}
}
