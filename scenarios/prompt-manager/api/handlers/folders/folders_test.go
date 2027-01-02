package folders

import (
	"encoding/json"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderLifecycle(t *testing.T) {
	data, base := t.TempDir(), t.TempDir()
	path := filepath.Join(base, "agents")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel string) {
		file := filepath.Join(path, rel)
		must(os.MkdirAll(filepath.Dir(file), 0700))
		must(os.WriteFile(file, []byte("private payload"), 0600))
	}
	write("one/Sam/agent.json")
	write("one/Sam/AGENT.md")
	write("two/Sam/AGENT.md")
	write(".git/agent.json")
	write("../outside/AGENT.md")
	must(os.Symlink(filepath.Join(base, "outside"), filepath.Join(path, "escape")))
	must(os.Symlink("one/Sam", filepath.Join(path, "alias")))
	must(os.Symlink(filepath.Join(base, "outside", "AGENT.md"), filepath.Join(path, "AGENT.md")))
	var router *mux.Router
	mount := func(paths ...string) {
		router = mux.NewRouter()
		Mount(router, data, strings.Join(paths, string(os.PathListSeparator)))
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "a", Source: identity.SourcePersonalLocal, Verified: true, Scopes: []string{"prompt-manager:read", "prompt-manager:write"}}
	call := func(action, id string, status int) []byte {
		t.Helper()
		method, url := "GET", "/agent-folders"
		if action != "" {
			method = "POST"
			url += "/" + action
		}
		req := httptest.NewRequest(method, url, strings.NewReader(`{"id":"`+id+`"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req.WithContext(identity.WithPrincipal(req.Context(), p)))
		if w.Code != status || strings.Contains(w.Body.String(), base) || strings.Contains(w.Body.String(), "private payload") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	list := func() root {
		t.Helper()
		var response struct {
			Roots             []root
			Enabled, ReadOnly bool
		}
		must(json.Unmarshal(call("", "", 200), &response))
		if !response.Enabled || !response.ReadOnly || len(response.Roots) != 1 {
			t.Fatal(response)
		}
		return response.Roots[0]
	}
	mount("relative", "/")
	if !strings.Contains(string(call("", "", 200)), `"enabled":false`) {
		t.Fatal("implicit scan")
	}
	mount(path, path, path+"/.")
	item := list()
	if item.Linked || item.Name != "agents" {
		t.Fatal(item)
	}
	call("preview", "../outside", 404)
	var r result
	for _, action := range []string{"preview", "link", "link"} {
		must(json.Unmarshal(call(action, item.ID, 200), &r))
		if r.Status != "available" || !r.ReadOnly || r.Root.Linked != (action == "link") || len(r.Matches) != 2 || r.Duplicates != 1 || r.Matches[0].ID == r.Matches[1].ID || r.Matches[0].Path != "one/Sam/agent.json" || r.Matches[1].Path != "two/Sam/AGENT.md" {
			t.Fatal(r)
		}
	}
	// A narrower approval changes relative paths, but not the candidate.
	mount(filepath.Join(path, "one"))
	nested := list()
	var preview result
	must(json.Unmarshal(call("preview", nested.ID, 200), &preview))
	if nested.Linked || len(preview.Matches) != 1 || preview.Matches[0].ID != r.Matches[0].ID || preview.Matches[0].Path != "Sam/agent.json" {
		t.Fatal("overlapping approvals must share candidate identity only", preview)
	}
	p.Subject = "b"
	must(json.Unmarshal(call("preview", list().ID, 200), &preview))
	if len(preview.Matches) != 1 || preview.Matches[0].ID == r.Matches[0].ID {
		t.Fatal("candidate identity crossed operators")
	}
	p.Subject = "a"
	mount(path)
	if list() != r.Root {
		t.Fatal("link lost on restart")
	}
	p.Subject = "b"
	if list().Linked {
		t.Fatal("shared links")
	}
	call("unlink", item.ID, 404)
	p.Subject = "a"
	p.Scopes = p.Scopes[:1]
	call("unlink", item.ID, 403)
	p.Scopes = p.Scopes[:2]
	p.Kind = identity.ActorAgent
	call("preview", item.ID, 401)
	p.Kind = identity.ActorHuman
	must(os.Rename(path, path+"-moved"))
	must(json.Unmarshal(call("preview", item.ID, 200), &r))
	if r.Status != "missing" || !r.Root.Linked || len(r.Matches) != 0 {
		t.Fatal(r)
	}
	must(os.Symlink(filepath.Join(base, "outside"), path))
	call("link", item.ID, http.StatusConflict)
	call("unlink", item.ID, 200)
	call("unlink", item.ID, 200)
	if list().Linked {
		t.Fatal("link remains")
	}
	body, err := os.ReadFile(path + "-moved/one/Sam/agent.json")
	must(err)
	if string(body) != "private payload" {
		t.Fatal("modified source")
	}
	mount()
	call("preview", item.ID, 404)
}

func TestOpenUnchangedDirectoryRejectsReplacement(t *testing.T) {
	base := t.TempDir()
	child := filepath.Join(base, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(base, "other"), 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	before, err := root.Lstat("child")
	if err != nil {
		t.Fatal(err)
	}
	opened, err := openUnchangedDirectory(root, "child", before)
	if err != nil {
		t.Fatal(err)
	}
	opened.Close()
	if err := os.Rename(child, filepath.Join(base, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", child); err != nil {
		t.Fatal(err)
	}
	if opened, err := openUnchangedDirectory(root, "child", before); err == nil {
		opened.Close()
		t.Fatal("accepted a replaced directory")
	}
}
