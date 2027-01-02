package domains

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
)

func TestDownloadInstaller(t *testing.T) {
	cliapptest.IsolateAgentEnvironment(t)
	body := []byte("private-linux-installer")
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != installerPath || q.Get("app") != "app" || q.Get("profile") != "one/two" || q.Get("download") != "job" || q.Get("sha256") == "" {
			t.Errorf("unexpected download %q", r.URL.String())
			http.Error(w, "wrong request", 400)
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()
	opts := cliutil.APIBaseOptions{DefaultBase: server.URL}
	app := &cliapp.ScenarioApp{APIClient: cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{BaseOptions: opts}), func() cliutil.APIBaseOptions { return opts }, func() string { return "" })}
	var cmd cliapp.Command
	for _, group := range SubcommandGroups(app, testManifest(t)) {
		if group.Name == "shops" {
			for _, c := range group.Subcommands {
				if c.Name == "download-installer" {
					cmd = c
				}
			}
		}
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "app.AppImage")
	run := func(digest string) error {
		ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, []string{"app", "one/two", "job", digest, dest}, app, io.Discard, io.Discard)
		if err != nil {
			return err
		}
		return cmd.RunCtx(ctx)
	}
	if err := run(strings.Repeat("d", 64)); err == nil {
		t.Fatal("changed bytes accepted")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatalf("partial installer retained %v", files)
	}
	if err := run(digest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != string(body) {
		t.Fatalf("wrong download %v", err)
	}
	if err := run(digest); err == nil {
		t.Fatal("overwrote existing file")
	}
}
