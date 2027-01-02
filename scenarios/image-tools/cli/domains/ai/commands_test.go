package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	aiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai/ai_v1connect"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobclient "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	models "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	modelclient "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

func aiCommands(t *testing.T, routes http.Handler) func(string, ...string) (string, error) {
	t.Helper()
	app := cliapptest.NewTestApp(t, routes)
	group, err := Register(app, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	return func(verb string, args ...string) (string, error) {
		cmd := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, "ai", verb)
		return cliapptest.RunCommand(t, cmd, app, args...)
	}
}

func TestGeneratedModelControls(t *testing.T) {
	src := writeImage(t, "sample.png", "fixture")
	type submission struct {
		id     string
		values map[string]any
	}
	received := make(chan submission, 10)
	run := aiCommands(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p sharedv1.AIParams
		if err := protojson.Unmarshal([]byte(r.FormValue("params")), &p); err != nil {
			t.Error(err)
			return
		}
		received <- submission{strings.TrimPrefix(r.URL.Path, "/api/v1/ai/"), p.GetOpParams().AsMap()}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"jobId":"job-one"}`)
	}))
	for _, tc := range []struct {
		verb, id string
		flags    []string
		want     map[string]any
	}{
		{"pose", "pose_extract", []string{"--box", "0,1,10,20", "--prepare", "Line-Art", "--max-people", "4"}, map[string]any{"box": []any{0., 1., 10., 20.}, "prepare": "line_art", "max_people": 4.}},
		{"pose-chart", "pose_chart_split", []string{"--grid", "2x4", "--gap", "0.04", "--padding", "0.1"}, map[string]any{"grid": "2x4", "gap": 0.04, "padding": 0.1}},
		{"pose-generate", "pose_generate", []string{"--prompt", "A toy", "--pose-cell", "8", "--pose-prepare", "auto", "--pose-strength", "1.3", "--character-strength", "0.8"}, map[string]any{"pose_cell": 8., "pose_prepare": "auto", "pose_strength": 1.3, "character_strength": 0.8}},
		{"image-to-object", "image_to_object", []string{"--mask", src, "--mesh-resolution", "256"}, map[string]any{"mesh_resolution": 256.}},
		{"color-transfer", "color_transfer", []string{"--mask", src, "--reference", src, "--flatten", "0.3", "--feather-px", "4"}, map[string]any{"flatten": 0.3, "feather_px": 4.}},
	} {
		out, err := run(tc.verb, append([]string{src}, tc.flags...)...)
		if err != nil || !strings.Contains(out, "job-one") {
			t.Fatalf("%s: %s %v", tc.verb, out, err)
		}
		got := <-received
		if got.id != tc.id || !reflect.DeepEqual(got.values, tc.want) {
			t.Errorf("%s: got %+v, want %v", tc.verb, got, tc.want)
		}
	}
	for _, args := range [][]string{
		{"generate", "--width", "bad"},
		{"generate", "--op-params", "null"},
		{"pose", src, "--op-params", `{"max_people":1}`, "--max-people", "4"},
		{"book-art-cover", "--width-in", "NaN"},
		{"book-art-cover", "--height-in", "0"},
		{"generate", "--seed", "bad"},
		{"generate", "--cfg-scale", "NaN"},
		{"generate", "--steps", "2.5"},
		{"pose", src, "--box", "1,2"},
		{"pose", src, "--box", "0,3,4,-5"},
		{"pose", src, "--max-people", "1.5"},
		{"pose-chart", src, "--padding", "NaN"},
		{"inpaint", src, "--mask", src, "--crop-context-pixels", "90"},
		{"inpaint", src, "--mask", src, "--crop-to-mask", "--crop-max-edge-px", "100"},
		{"image-to-object", src, "--mesh-resolution", "512"},
	} {
		if _, err := run(args[0], args[1:]...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if len(received) != 0 {
		t.Fatal("invalid options reached submission")
	}
}

type discovery struct {
	aiconnect.UnimplementedAIServiceHandler
	modelclient.UnimplementedModelsServiceHandler
	t *testing.T
}

func (discovery) ListAIOperations(context.Context, *connect.Request[aiv1.ListAIOperationsRequest]) (*connect.Response[aiv1.ListAIOperationsResponse], error) {
	return connect.NewResponse(&aiv1.ListAIOperationsResponse{Operations: []*aiv1.AIOperationInfo{{Name: "text_to_image", Summary: "Create a picture"}}}), nil
}
func (d discovery) ExplainResolution(_ context.Context, r *connect.Request[models.ExplainResolutionRequest]) (*connect.Response[models.ExplainResolutionResponse], error) {
	if r.Msg.Operation != "text_to_image" || r.Msg.ModelId != "fixture" || len(r.Msg.Adapters) != 2 || r.Msg.Adapters[0].Scale != 0.5 || r.Msg.Adapters[1].ConditioningImageKey != "input/card" {
		d.t.Errorf("explain options: %v", r.Msg)
	}
	return connect.NewResponse(&models.ExplainResolutionResponse{Resolution: &models.Resolution{
		ModelId: r.Msg.ModelId, Support: "derived", Technique: "local", PipelineClass: "paint", Tier: "local", Warnings: []string{"model requires setup"},
		ConsentRequired: true, ConsentReason: "fixture rule", Caveat: "needs a model", Adapters: []*models.ResolvedAdapter{{Id: "paint"}},
	}}), nil
}

func TestInspectModelsWithoutSubmitting(t *testing.T) {
	routes := http.NewServeMux()
	server := discovery{t: t}
	routes.Handle(aiconnect.NewAIServiceHandler(server))
	routes.Handle(modelclient.NewModelsServiceHandler(server))
	run := aiCommands(t, routes)
	if out, err := run("list"); err != nil || !strings.Contains(out, "text_to_image") {
		t.Errorf("list: %s, %v", out, err)
	}
	out, err := run("generate", "--model", "fixture", "--explain", "--lora", "paint:0.5", "--ip-adapter", "style:0.7:input/card")
	if err != nil || !strings.Contains(out, "fixture rule") || !strings.Contains(out, "model requires setup") {
		t.Errorf("explain: %s, %v", out, err)
	}
}

func TestBookArtPresetWaitsForTheDeclaredSteps(t *testing.T) {
	png := printPNGFixture(t, 300, 600, 11812)
	calls := make(chan string, 5)
	routes := http.NewServeMux()
	routes.HandleFunc("POST /api/v1/recipes", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Width     float64 `json:"width_in"`
			Height    float64 `json:"height_in"`
			Preset    string  `json:"preset_id"`
			Operation string  `json:"operation_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.Preset != "book_art_cover" || len(body.Operation) != 36 {
			t.Errorf("bad preset: %v", body)
		}
		if body.Width == 6 && body.Height == 9 {
			calls <- "default"
		} else if body.Width == 1 && body.Height == 2 {
			calls <- "print"
		} else {
			t.Errorf("bad dimensions: %v", body)
		}
		_, _ = io.WriteString(w, `{"id":"one","status":"running"}`)
	})
	routes.HandleFunc("GET /api/v1/recipes/one", func(w http.ResponseWriter, r *http.Request) {
		calls <- "get"
		_, _ = io.WriteString(w, `{"id":"one","status":"completed","final_result_ref":"print/result.png","stages":[
          {"operation":"text_to_image","state":"succeeded"},
          {"operation":"upscale","state":"succeeded"},
          {"operation":"print_prep","state":"succeeded","result_meta":{"resolved_dpi":"300","resolved_width_px":"300","resolved_height_px":"600","resolved_ink_coverage":"0.06"}}
        ]}`)
	})
	routes.HandleFunc("GET /api/v1/blobs/print/result.png", func(w http.ResponseWriter, r *http.Request) { calls <- "blob"; _, _ = w.Write(png) })
	run := aiCommands(t, routes)
	if _, err := run("book-art-cover", "--prompt", "Kites", "--wait"); err == nil {
		t.Error("missing print destination")
	}
	if out, err := run("book-art-cover", "--prompt", "Kites"); err != nil || !strings.Contains(out, "print_prep") {
		t.Fatalf("submit: %s, %v", out, err)
	}
	path := filepath.Join(t.TempDir(), "tested.png")
	out, err := run("book-art-cover", "--prompt", "Kites", "--width-in", "1", "--height-in", "2", "--wait", "--out", path, "--json")
	var receipt bookArtReceipt
	if err != nil || json.Unmarshal([]byte(out), &receipt) != nil || receipt.WidthPixels != 300 || receipt.HeightPixels != 600 || receipt.DPI < 300 || receipt.Output != path {
		t.Fatalf("receipt: %s %v", out, err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, png) {
		t.Errorf("retained print: %v", err)
	}
	for _, want := range []string{"default", "print", "get", "blob"} {
		if len(calls) == 0 || <-calls != want {
			t.Fatalf("missing %s", want)
		}
	}
}

type generationWait struct {
	jobclient.UnimplementedJobsServiceHandler
}

func (generationWait) WaitJob(_ context.Context, r *connect.Request[jobs.WaitJobRequest]) (*connect.Response[jobs.WaitJobResponse], error) {
	j := &jobs.Job{Id: r.Msg.Id, State: jobs.JobState_JOB_STATE_SUCCEEDED, ResultRef: "image/" + r.Msg.Id}
	if r.Msg.Id == "kite" {
		j.Request = &jobs.JobRequest{ModelId: "routed-model", Tier: "local-gpu"}
		j.ResultMeta = map[string]string{"execution_tier": "local-gpu", "gpu_claim_bytes": "3758096384", "gpu_residency": "streamed", "inference_placement": "sequential_cpu_offload"}
	}
	if r.Msg.Id == "fail" {
		j.State = jobs.JobState_JOB_STATE_FAILED
		j.Error = "fixture refused"
	}
	return connect.NewResponse(&jobs.WaitJobResponse{Job: j}), nil
}

func TestGeneratedOutputWaitAndFormat(t *testing.T) {
	routes := http.NewServeMux()
	routes.Handle(jobclient.NewJobsServiceHandler(generationWait{}))
	routes.HandleFunc("POST /api/v1/ai/text_to_image", func(w http.ResponseWriter, r *http.Request) {
		var p sharedv1.AIParams
		if err := protojson.Unmarshal([]byte(r.FormValue("params")), &p); err != nil {
			t.Error(err)
			return
		}
		if len(p.Adapters) != 1 || p.Adapters[0].AdapterId != "paint" || p.Adapters[0].Scale != 0.5 {
			t.Errorf("adapter lost: %v", &p)
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"jobId": p.Prompt})
	})
	pixels := printPNGFixture(t, 10, 20, 11812)
	routes.HandleFunc("GET /api/v1/blobs/image/kite", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pixels) })
	run := aiCommands(t, routes)
	dir := t.TempDir()
	for _, tc := range []struct {
		prompt, output, want string
		json                 bool
	}{
		{"kite", "image.jpg", "image.png", true},
		{"kite", "drawing.png", "drawing.png", false},
		{"fail", "failed.png", "fixture refused", true},
		{"missing", "missing.png", "download result failed", false},
		{"kite", "absent/bad.png", "write output", false},
	} {
		args := []string{"--prompt", tc.prompt, "--wait", "--out", filepath.Join(dir, tc.output), "--lora", "paint:0.5"}
		if tc.json {
			args = append(args, "--json")
		}
		out, err := run("generate", args...)
		if strings.HasSuffix(tc.want, ".png") {
			if err != nil || !strings.Contains(out, tc.want) {
				t.Errorf("written path: %s %v", out, err)
			}
			if tc.json {
				var receipt map[string]any
				if json.Unmarshal([]byte(out), &receipt) != nil || receipt["gpu_claim_bytes"] != "3758096384" || receipt["gpu_residency"] != "streamed" || receipt["execution_tier"] != "local-gpu" || receipt["model"] != "routed-model" {
					t.Errorf("missing terminal binding in JSON: %s", out)
				}
			} else if !strings.Contains(out, "routed-model/local-gpu") || !strings.Contains(out, "GPU grant 3.50 GiB (streamed)") || !strings.Contains(out, "sequential_cpu_offload") {
				t.Errorf("missing terminal binding: %s", out)
			}
			data, err := os.ReadFile(filepath.Join(dir, tc.want))
			if err != nil || !bytes.Equal(data, pixels) {
				t.Errorf("pixel download: %v", err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", tc.want, err)
		}
	}
}
