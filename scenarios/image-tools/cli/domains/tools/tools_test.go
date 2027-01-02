package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	client "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog/catalog_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

type testCatalog struct {
	t     *testing.T
	count int
}

func (c *testCatalog) GetOperationCatalog(_ context.Context, r *connect.Request[catalog.GetOperationCatalogRequest]) (*connect.Response[commonv1.MediaOperationCatalog], error) {
	if r.Msg.Family != "edit" {
		c.t.Errorf("lost family: %v", r.Msg)
	}
	return connect.NewResponse(&commonv1.MediaOperationCatalog{Operations: []*commonv1.MediaOperation{{Id: "resize", Summary: "Size the picture"}}}), nil
}
func (c *testCatalog) GetToolRun(_ context.Context, r *connect.Request[catalog.GetToolRunRequest]) (*connect.Response[catalog.ToolRun], error) {
	if r.Msg.Id != "abc" {
		c.t.Errorf("lost run ID %s", r.Msg.Id)
	}
	return connect.NewResponse(&catalog.ToolRun{Id: "abc", Status: "completed", FinalResultRef: "print/one.png"}), nil
}

func (c *testCatalog) RunTool(_ context.Context, r *connect.Request[catalog.RunToolRequest]) (*connect.Response[catalog.RunToolResponse], error) {
	c.count++
	m := r.Msg
	if m.Operation != "resize" || m.OperationId != "same" || m.Inputs["image"] != "private/frame.png" || m.Settings.AsMap()["width"] != float64(40) {
		c.t.Errorf("unexpected request: %v", m)
	}
	return connect.NewResponse(&catalog.RunToolResponse{Outcome: &catalog.RunToolResponse_Result{Result: &sharedv1.RunOpResponse{JobId: "job-one"}}}), nil
}

func commandRunner(t *testing.T, core *cliapp.ScenarioApp, register func(*cliapp.ScenarioApp, []byte) (cliapp.SubcommandGroup, error)) func(string, ...string) (string, error) {
	t.Helper()
	group, err := register(core, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	return func(name string, args ...string) (string, error) {
		t.Helper()
		command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, group.Name, name)
		return cliapptest.RunCommand(t, command, core, args...)
	}
}

// cli-health, typed program bindings and the native command must agree
// about which flags hold JSON. Exercise the actual published manifest.
func TestRunUsesTypedJSONBindings(t *testing.T) {
	group, err := Register(nil, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	cmd := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, "tools", "run")
	descriptor := (&catalog.RunToolRequest{}).ProtoReflect().Descriptor()
	for _, flag := range cmd.Args.Flags {
		resolved, err := cliapp.ResolveArgField(descriptor, flag.Name, cmd.Args)
		if err != nil {
			t.Error(err)
			continue
		}
		field := resolved.Path[len(resolved.Path)-1]
		if cliapp.ScalarDecodableField(field) {
			continue
		}
		if resolved.Kind != "json_inline" || string(field.Name()) != flag.Name {
			t.Errorf("--%s must decode inline JSON into its typed field, got %q for %s", flag.Name, resolved.Kind, field.FullName())
		}
	}
	ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, []string{
		"inpaint", "--inputs", `{"image":"input/a","mask":"input/b"}`,
		"--settings", `{"prompt":"green square","inpaint_crop_to_mask":true}`,
		"--ai", `{"seed":0,"modelOverride":"fixture"}`, "--operation-id", "same",
	}, nil, io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	req, err := runRequest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if req.Operation != "inpaint" || req.OperationId != "same" || req.Inputs["mask"] != "input/b" || req.Settings.AsMap()["inpaint_crop_to_mask"] != true || req.GetAi().GetModelOverride() != "fixture" || req.Ai.Seed == nil || req.Ai.GetSeed() != 0 {
		t.Fatalf("lost managed inputs, settings or model choices: %v", req)
	}
}

func TestPublicToolCommands(t *testing.T) {
	s := &testCatalog{t: t}
	routes := http.NewServeMux()
	routes.Handle(client.NewCatalogServiceHandler(s))
	routes.Handle(client.NewToolServiceHandler(s))
	run := commandRunner(t, cliapptest.NewTestApp(t, routes), Register)
	out, err := run("list", "--family", "edit")
	if err != nil || !strings.Contains(out, "resize") {
		t.Fatalf("list: %q %v", out, err)
	}
	out, err = run("run", "resize", "--inputs", `{"image":"private/frame.png"}`, "--settings", `{"width":40}`, "--operation-id", "same")
	if err != nil || !strings.Contains(out, "job-one") {
		t.Fatalf("run: %q %v", out, err)
	}
	for _, args := range [][]string{{"--inputs", "{"}, {"--settings", "[]"}, {"--settings", "null"}, {"--ai", `{"imaginary":"x"}`}, {"--inputs", `{"image":42}`}} {
		if _, err := run("run", append([]string{"resize"}, args...)...); err == nil {
			t.Errorf("accepted malformed input: %s", args)
		}
	}
	out, err = run("get", "abc")
	if err != nil || !strings.Contains(out, "print/one.png") {
		t.Fatalf("get: %q %v", out, err)
	}
	if s.count != 1 {
		t.Errorf("submitted %d times", s.count)
	}
}

func TestStepCommands(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "step.json")
	path := filepath.Join(dir, "proof.png")
	doc := `{"title":"Blue","steps":[{"tool":"adjust","id":"a"}]}`
	if err := os.WriteFile(file, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	type call struct{ method, path, body string }
	seen := make(chan call, 15)
	server := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var content []byte
		if strings.HasSuffix(r.URL.Path, "/assets") {
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			content, _ = io.ReadAll(f)
		} else {
			content, _ = io.ReadAll(r.Body)
		}
		seen <- call{r.Method, strings.TrimPrefix(r.URL.RequestURI(), "/api/v1/steps"), string(content)}
		if strings.HasSuffix(r.URL.Path, "/preview") {
			_, _ = io.WriteString(w, "image data")
			return
		}
		_, _ = io.WriteString(w, `{"ack":true}`)
	})
	run := commandRunner(t, cliapptest.NewTestApp(t, server), Steps)
	for _, tc := range []struct {
		verb string
		args []string
		want call
	}{
		{"list", []string{"--photo-id", "x / y", "--kind", "draft"}, call{"GET", "?kind=draft&photo_id=x+%2F+y", ""}},
		{"get", []string{"abc", "--revision", "v1"}, call{"GET", "/abc?revision=v1", ""}},
		{"create", []string{file}, call{"POST", "", doc}},
		{"update", []string{"abc", file}, call{"PUT", "/abc", doc}},
		{"render", []string{"abc", "--revision", "v1", "--remake"}, call{"POST", "/abc/render", `{"remake":true,"revision":"v1"}`}},
		{"restore", []string{"abc", "--revision", "v1"}, call{"POST", "/abc/restore", `{"revision":"v1"}`}},
		{"asset", []string{file}, call{"POST", "/assets", doc}},
		{"keep", []string{"output/a"}, call{"POST", "/keep", `{"ref":"output/a"}`}},
		{"preview", []string{file, "--out", path}, call{"POST", "/preview", doc}},
	} {
		out, err := run(tc.verb, tc.args...)
		if err != nil || !json.Valid([]byte(out)) {
			t.Fatalf("%s: %v, %q", tc.verb, err, out)
		}
		got := <-seen
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.verb, got, tc.want)
		}
	}
	if _, err := run("preview", file, "--out", path); err == nil {
		t.Error("overwrote a preview")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "image data" {
		t.Errorf("bad preview %q %v", b, err)
	}
	if _, err := run("get", "../a"); err == nil {
		t.Error("accepted path instead of id")
	}
}

func TestInvalidStepDocumentsAreRejectedLocally(t *testing.T) {
	run := commandRunner(t, cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid document reached %s", r.URL.Path)
	})), Steps)
	file := filepath.Join(t.TempDir(), "bad.json")
	if _, err := run("create", file); err == nil {
		t.Error("accepted missing document")
	}
	for _, bad := range []string{"null", "[]", "{", strings.Repeat(" ", (1<<20)+1) + "{}"} {
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := run("create", file); err == nil {
			t.Errorf("accepted invalid document of %d bytes", len(bad))
		}
	}
}
