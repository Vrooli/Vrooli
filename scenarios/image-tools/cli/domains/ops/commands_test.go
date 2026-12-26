package ops

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobclient "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	ops "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	opsclient "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops/ops_v1connect"
)

type fixtureService struct {
	jobclient.UnimplementedJobsServiceHandler
}

func (fixtureService) ListOperations(context.Context, *connect.Request[ops.ListOperationsRequest]) (*connect.Response[ops.ListOperationsResponse], error) {
	return connect.NewResponse(&ops.ListOperationsResponse{Operations: []*ops.OperationInfo{
		{Name: "resize", Category: "edit", Summary: "Change the size"},
	}}), nil
}

const archive = "synthetic archive"

func (fixtureService) WaitJob(_ context.Context, req *connect.Request[jobs.WaitJobRequest]) (*connect.Response[jobs.WaitJobResponse], error) {
	if req.Msg.Id != "queued-job" {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown job %s", req.Msg.Id))
	}
	return connect.NewResponse(&jobs.WaitJobResponse{Job: &jobs.Job{
		Id: req.Msg.Id, State: jobs.JobState_JOB_STATE_SUCCEEDED,
		ResultRef: "result/archive.zip", ResultMeta: map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(archive)))},
	}}), nil
}

func pixelService(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(opsclient.NewOpsServiceHandler(fixtureService{}))
	mux.Handle(jobclient.NewJobsServiceHandler(fixtureService{}))
	mux.HandleFunc("POST /api/v1/import/link", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.WriteHeader(http.StatusCreated)
		switch in["url"] {
		case "https://images.example/poster.png":
			_, _ = io.WriteString(w, `{"input_ref":"input/poster.png","width":32,"height":16,"format":"png"}`)
		case "https://images.example/malformed":
			_, _ = io.WriteString(w, "[")
		default:
			_, _ = io.WriteString(w, "{}")
		}
	})
	mux.HandleFunc("GET /api/v1/blobs/result/archive.zip", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, archive)
	})
	mux.HandleFunc("POST /api/v1/ops/{op}", func(w http.ResponseWriter, r *http.Request) {
		checkFile := func(name, want string) {
			part, _, err := r.FormFile(name)
			if err != nil {
				t.Error(err)
				return
			}
			defer part.Close()
			b, err := io.ReadAll(part)
			if err != nil || string(b) != want {
				t.Errorf("%s: %s %v", name, b, err)
			}
		}
		checkFile("file", "source")
		op := r.PathValue("op")
		var params map[string]map[string]any
		if err := json.Unmarshal([]byte(r.FormValue("params")), &params); err != nil || params[op] == nil || r.URL.Query().Get("output") != "bytes" {
			t.Errorf("%s: invalid params %q: %v", r.URL, r.FormValue("params"), err)
		}
		switch op {
		case "resize":
			if params[op]["width"] != float64(32) || params[op]["fit"] != "stretch" || r.URL.Query().Get("format") != "png" {
				t.Errorf("resize %v %s", params, r.URL)
			}
		case "overlay":
			checkFile("overlay", "layer")
			if params[op]["opacity"] != 0.5 {
				t.Errorf("opacity: %v", params)
			}
		case "composite", "parallax":
			checkFile("plate0", "layer")
			if op == "parallax" {
				if r.Header.Get("Idempotency-Key") != "retry-id" {
					t.Errorf("lost operation ID")
				}
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, `{"jobId":"queued-job"}`)
				return
			}
		case "metadata":
			w.Header().Set("X-Image-Tools-Format", "json")
			_, _ = io.WriteString(w, `{"camera":"test"}`)
			return
		case "icon_container":
			if fmt.Sprint(params[op]["sizes"]) != "[16 32]" {
				t.Errorf("icon sizes: %v", params[op])
			}
		case "crop":
			http.Error(w, "invalid rectangle", http.StatusUnprocessableEntity)
			return
		default:
			t.Errorf("unexpected operation %q", op)
		}
		w.Header().Set("X-Image-Tools-Job-Id", "example")
		w.Header().Set("X-Image-Tools-Width", "32")
		w.Header().Set("X-Image-Tools-Height", "16")
		w.Header().Set("X-Image-Tools-Format", "png")
		_, _ = io.WriteString(w, "changed pixels")
	})
	return mux
}

func TestGeneratedPixelCommands(t *testing.T) {
	dir := t.TempDir()
	file := func(name, data string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	src := file("source.png", "source")
	layer := file("layer.png", "layer")
	scene := file("scene.json", `{"composite":{"plates":[{}]}}`)
	motion := file("motion.json", `{"parallax":{"scene":{"plates":[{}]}}}`)
	app := cliapptest.NewTestApp(t, pixelService(t))
	group, err := Register(app, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) (string, error) {
		cmd := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, name)
		return cliapptest.RunCommand(t, cmd, app, args...)
	}
	if out, err := run("list"); err != nil || !strings.Contains(out, "resize") {
		t.Errorf("list: %s, %v", out, err)
	}
	if out, err := run("import-link", "https://images.example/poster.png"); err != nil || !strings.Contains(out, "input/poster.png") {
		t.Errorf("import: %v %s", err, out)
	}
	if out, err := run("metadata", src); err != nil || !strings.Contains(out, "camera") {
		t.Errorf("metadata: %s, %v", out, err)
	}
	for _, tc := range []struct {
		verb, filename, want string
		flags                []string
	}{
		{"icon-container", "icon.ico", "changed pixels", []string{"--sizes", "16", "--sizes", "32"}},
		{"resize", "size.png", "changed pixels", []string{"--width", "32", "--fit", "stretch"}},
		{"overlay", "badge.png", "changed pixels", []string{"--overlay", layer, "--opacity", "0.5"}},
		{"composite", "flat.png", "changed pixels", []string{"--params-file", scene, "--plate", layer}},
		{"parallax", "layers.zip", archive, []string{"--params-file", motion, "--plate", layer, "--operation-id", "retry-id"}},
	} {
		path := filepath.Join(dir, tc.filename)
		args := append([]string{src, "--out", path}, tc.flags...)
		if _, err := run(tc.verb, args...); err != nil {
			t.Errorf("%s: %v", tc.verb, err)
			continue
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != tc.want {
			t.Errorf("%s: %s %v", tc.verb, b, err)
		}
	}
	invalid := file("invalid.json", "[")
	for _, args := range [][]string{
		{"composite", src, "--params-file", invalid},
		{"composite", src, "--params-file", motion},
		{"composite", src, "--params-file", scene},
		{"composite", src, "--params-file", scene, "--plate", layer},
		{"parallax", src, "--params-file", scene},
		{"parallax", src, "--params-file", motion, "--plate", layer, "--out", filepath.Join(dir, "result.zip")},
		{"resize", src, "--width", "bad"},
		{"crop", src},
		{"import-link", "https://images.example/malformed"},
		{"import-link", "https://images.example/no-ref"},
		{"composite", src, "--params-file", src + ".absent"},
		{"composite", src, "--params-file", scene, "--plate", src + ".absent", "--out", filepath.Join(dir, "bad.png")},
		{"overlay", src, "--overlay", src + ".absent"},
		{"resize", src + ".absent"},
		{"icon-container", src, "--sizes", "not-an-integer"},
		{"resize", src, "--width", "32", "--fit", "stretch", "--out", filepath.Join(dir, "missing", "bad.png")},
	} {
		if _, err := run(args[0], args[1:]...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
