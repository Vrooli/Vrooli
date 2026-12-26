package video

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestDeclaredVideoAttachmentsAndGeneration(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input")
	extra := filepath.Join(dir, "extra")
	for path, value := range map[string]string{input: "main", extra: "other"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	type request struct {
		name, key, media, port, second string
		settings                       map[string]any
	}
	received := make(chan request, 16)
	app := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := request{name: strings.TrimPrefix(r.URL.Path, "/api/v1/video/"), key: r.Header.Get("Idempotency-Key")}
		var params []byte
		if r.Header.Get("Content-Type") == "application/json" {
			params, _ = io.ReadAll(r.Body)
		} else {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
				return
			}
			params = []byte(r.FormValue("params"))
			for field := range r.MultipartForm.File {
				f, _, err := r.FormFile(field)
				if err != nil {
					t.Error(err)
					return
				}
				data, err := io.ReadAll(f)
				_ = f.Close()
				if err != nil {
					t.Error(err)
					return
				}
				if field == "file" {
					c.media = string(data)
				} else {
					c.port, c.second = field, string(data)
				}
			}
		}
		if err := json.Unmarshal(params, &c.settings); err != nil {
			t.Error(err)
		}
		received <- c
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"jobId":"job-one"}`)
	}))
	group, err := Register(app, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	run := func(verb string, args ...string) (string, error) {
		command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, "video", verb)
		return cliapptest.RunCommand(t, command, app, args...)
	}
	for _, c := range []struct {
		verb, port string
		args       []string
	}{
		{"generate", "", []string{"--params", `{"prompt":"Blowing leaves"}`}},
		{"assemble", "", []string{input}},
		{"edit", "overlay", []string{input, "--overlay", extra}},
		{"segment", "background", []string{input, "--background", extra, "--params", `{"mode":"cutout"}`}},
		{"join", "next", []string{input, "--next", extra, "--params", "{}"}},
		{"face-swap", "reference", []string{input, "--reference", extra, "--consent-affirmed"}},
		{"appearance", "reference", []string{input, "--reference", extra, "--consent-affirmed", "--parts", "hair,upper-clothes", "--prompt", "bright green"}},
	} {
		out, err := run(c.verb, append(c.args, "--operation-id", "same-id")...)
		if err != nil || !strings.Contains(out, "job-one") {
			t.Fatalf("%s: %s, %v", c.verb, out, err)
		}
		got := <-received
		if got.name != c.verb || got.key != "same-id" || got.port != c.port || (c.verb != "generate" && got.media != "main") || (c.port != "" && got.second != "other") {
			t.Errorf("%s lost file or retry id: %+v", c.verb, got)
		}
		if c.verb == "generate" && got.settings["prompt"] != "Blowing leaves" {
			t.Errorf("prompt: %+v", got)
		}
		if c.port == "reference" && (got.settings["consent_affirmed"] != true || got.settings["fps"] != float64(24)) {
			t.Errorf("consent or frame rate: %+v", got)
		}
	}
	for _, a := range [][]string{
		{"edit", input, "--params", "[]"},
		{"appearance", input, "--reference", extra, "--consent-affirmed", "--parts", "hair,hair"},
		{"join", input, "--params", "{}"},
		{"generate", "--params", "{}", "--operation-id", strings.Repeat("a", 129)},
	} {
		if _, err := run(a[0], a[1:]...); err == nil {
			t.Errorf("accepted %v", a)
		}
	}
	if len(received) != 0 {
		t.Error("rejected commands reached server")
	}
}
