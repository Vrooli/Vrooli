package quality

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapptest"
	j "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	m "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	models "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"
	q "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/quality"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/quality/quality_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/cli/internal/testutil/clitest"
)

func TestQualityDiscovery(t *testing.T) {
	clitest.RPC(t, Register, "profiles", api.QualityServiceListQualityProfilesProcedure, &q.ListQualityProfilesRequest{}, &q.ListQualityProfilesResponse{EvaluatorVersion: "test-v1", Profiles: []*q.QualityProfile{{Id: "light", Description: "Light check"}}}, "test-v1", "Light check")
	clitest.RPC(t, Register, "report run", api.QualityServiceGetEvaluationReportProcedure, &q.GetEvaluationReportRequest{JobId: "run"}, &q.EvaluationReport{JobId: "run", Passed: true}, "run", "passed=true")
}

func TestEvaluateUploadsRelativeAssetsOnceAndRetainsFailedReport(t *testing.T) {
	dir := t.TempDir()
	for path, body := range map[string]string{
		"sample.png": "fixture", "manifest.json": `{"cases":[{"id":"a","input":"sample.png","reference":"./sample.png","output":"sample.png"}]}`,
		"baseline.json": `{"jobId":"base"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	command := "evaluate " + filepath.Join(dir, "manifest.json") + " --baseline " + filepath.Join(dir, "baseline.json") + " --out " + filepath.Join(dir, "report.json")
	for _, test := range []struct{ args, jobID, wantError string }{
		{"", "run", "quality gate failed"}, {" --report-only", "run", ""}, {" --report-only", "wrong", "report identity"},
	} {
		t.Run(test.jobID+test.args, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST /api/v1/quality/evaluate", func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseMultipartForm(4096); err != nil {
					t.Error(err)
					return
				}
				var manifest q.EvaluationManifest
				if err := protojson.Unmarshal([]byte(r.FormValue("manifest")), &manifest); err != nil || len(manifest.Cases) != 1 {
					t.Error(err)
					return
				}
				c := manifest.Cases[0]
				if c.Reference != "asset_0" || c.Input != c.Output || c.Reference != c.Input || len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File[c.Input]) != 1 || r.FormValue("baseline") != `{"jobId":"base"}` {
					t.Errorf("bad upload: %v", r.MultipartForm)
				}
				w.WriteHeader(http.StatusAccepted)
				fmt.Fprint(w, `{"jobId":"run"}`)
			})
			clitest.Unary(t, mux, jobs.JobsServiceWaitJobProcedure, &j.WaitJobRequest{Id: "run"}, &j.WaitJobResponse{Job: &j.Job{Id: "run", State: j.JobState_JOB_STATE_SUCCEEDED}})
			report := &q.EvaluationReport{JobId: test.jobID, Operation: "resize", ResultRef: "stored", Violations: []*q.GateViolation{{CaseId: "a", Metric: "ssim", Reason: "too low"}}}
			clitest.Unary(t, mux, api.QualityServiceGetEvaluationReportProcedure, &q.GetEvaluationReportRequest{JobId: "run"}, report)
			if test.jobID != "run" {
				if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{"jobId":"run"}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			out := clitest.Check(t, Register, mux, command+test.args, test.wantError)
			if test.jobID == "run" && !strings.Contains(out, "too low") {
				t.Fatalf("missing violation in %s", out)
			}
			data, err := os.ReadFile(filepath.Join(dir, "report.json"))
			var retained q.EvaluationReport
			if err != nil || protojson.Unmarshal(data, &retained) != nil || retained.JobId != "run" || retained.Passed {
				t.Errorf("retained report %s, %v", data, err)
			}
		})
	}
}

func TestCaptionComparePairedFixtureThroughCLI(t *testing.T) {
	mux := http.NewServeMux()
	var accepted, judged atomic.Int32
	mux.Handle(models.ModelsServiceGetModelProcedure, connect.NewUnaryHandler(models.ModelsServiceGetModelProcedure, func(_ context.Context, r *connect.Request[m.GetModelRequest]) (*connect.Response[m.GetModelResponse], error) {
		if !r.Msg.VerifyComposition {
			t.Error("preflight did not request verified composition")
		}
		return connect.NewResponse(&m.GetModelResponse{Model: &m.Model{Id: r.Msg.Id, Install: &m.InstallState{Installed: true}}, VerifiedCompositionSha256: strings.Repeat("1", 64)}), nil
	}))
	mux.Handle(models.ModelsServiceExplainResolutionProcedure, connect.NewUnaryHandler(models.ModelsServiceExplainResolutionProcedure, func(_ context.Context, r *connect.Request[m.ExplainResolutionRequest]) (*connect.Response[m.ExplainResolutionResponse], error) {
		if !r.Msg.ForceCpu || r.Msg.AllowByok || r.Msg.FallbackPolicy != "local_only" {
			t.Errorf("unexpected routing: %v", r.Msg)
		}
		return connect.NewResponse(&m.ExplainResolutionResponse{Resolution: &m.Resolution{ModelId: r.Msg.ModelId, Tier: "local-cpu", Support: "native"}}), nil
	}))
	mux.HandleFunc("POST /api/v1/ai/caption", func(w http.ResponseWriter, r *http.Request) {
		p := &shared.AIParams{}
		if err := protojson.Unmarshal([]byte(r.FormValue("params")), p); err != nil || !p.ForceCpu || p.FallbackPolicy != "local_only" || p.Priority != "batch" || p.AllowReclaim == nil || p.GetAllowReclaim() || p.Prompt == "" {
			t.Errorf("params: %v %v", p, err)
		}
		n := accepted.Add(1)
		if (n <= 10) != (p.ModelOverride == "first") {
			t.Errorf("out of order %d %s", n, p.ModelOverride)
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprintf(w, `{"jobId":"%s-%d","modelId":"%s","tier":"local-cpu"}`, p.ModelOverride, n, p.ModelOverride)
	})
	mux.Handle(jobs.JobsServiceWaitJobProcedure, connect.NewUnaryHandler(jobs.JobsServiceWaitJobProcedure, func(_ context.Context, r *connect.Request[j.WaitJobRequest]) (*connect.Response[j.WaitJobResponse], error) {
		id := r.Msg.Id
		return connect.NewResponse(&j.WaitJobResponse{Job: &j.Job{Id: id, State: j.JobState_JOB_STATE_SUCCEEDED, ResultRef: id, ResultMeta: map[string]string{"model": strings.Split(id, "-")[0], "tier": "local-cpu", "backend": "test"}}}), nil
	}))
	mux.HandleFunc("GET /api/v1/blobs/{ref}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"caption":"sample","backend":"test","model":"%s"}`, strings.Split(r.PathValue("ref"), "-")[0])
	})
	mux.HandleFunc("POST /api/v1/quality/evaluate", func(w http.ResponseWriter, r *http.Request) {
		var manifest q.EvaluationManifest
		if err := protojson.Unmarshal([]byte(r.FormValue("manifest")), &manifest); err != nil || len(manifest.Cases) != 5 || manifest.DatasetId != captionDatasetID {
			t.Errorf("bad case set %v", err)
		}
		n := judged.Add(1)
		base := r.FormValue("baseline")
		if n <= 2 && base != "" || n > 2 && !strings.Contains(base, fmt.Sprintf("evaluation-%d", n-2)) {
			t.Errorf("evaluation %d uses %q", n, base)
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprintf(w, `{"jobId":"evaluation-%d"}`, n)
	})
	mux.Handle(api.QualityServiceGetEvaluationReportProcedure, connect.NewUnaryHandler(api.QualityServiceGetEvaluationReportProcedure, func(_ context.Context, r *connect.Request[q.GetEvaluationReportRequest]) (*connect.Response[q.EvaluationReport], error) {
		return connect.NewResponse(&q.EvaluationReport{JobId: r.Msg.JobId, Passed: true, Complete: true, PromotionEligible: true}), nil
	}))
	dir := filepath.Join(t.TempDir(), "paired")
	cmd := "caption-compare " + frozenCaptionCorpusPath(t) + " --models first,second --out-dir " + dir
	clitest.Check(t, Register, mux, cmd, "", "promotion eligible=true", "visual-question-answering")
	clitest.Check(t, Register, mux, cmd, "empty")
	if accepted.Load() != 20 || judged.Load() != 4 {
		t.Errorf("jobs %d evaluations %d", accepted.Load(), judged.Load())
	}
	for _, model := range []string{"first", "second"} {
		data, err := os.ReadFile(filepath.Join(dir, model+"-run.json"))
		var run captionModelRun
		if err != nil || json.Unmarshal(data, &run) != nil || len(run.Tasks) != 10 || run.State != "outputs-complete" {
			t.Fatalf("run receipt %v %s", err, data)
		}
	}
}

func TestCaptionInterruptedWaitAcceptsTerminalCancellation(t *testing.T) {
	mux := http.NewServeMux()
	clitest.Unary(t, mux, jobs.JobsServiceCancelJobProcedure, &j.CancelJobRequest{Id: "run"}, &j.CancelJobResponse{Job: &j.Job{Id: "run", State: j.JobState_JOB_STATE_CANCELING}})
	clitest.Unary(t, mux, jobs.JobsServiceWaitJobProcedure, &j.WaitJobRequest{Id: "run"}, &j.WaitJobResponse{Job: &j.Job{Id: "run", State: j.JobState_JOB_STATE_CANCELED}})
	job, err := cancelCaptionJob(context.Background(), cliapptest.NewTestApp(t, mux), "run")
	if err != nil || job.GetState() != j.JobState_JOB_STATE_CANCELED {
		t.Fatalf("cancellation cleanup %v %v", job, err)
	}
}

// Capture the crash-recovery receipt at the moment a job enters its owner wait.
type observedRuntime struct {
	*fakeCaptionRuntime
	path     string
	state    string
	snapshot []byte
}

func (r *observedRuntime) wait(ctx context.Context, id string) (*j.Job, error) {
	r.snapshot, _ = os.ReadFile(r.path)
	if r.state == "wait-failed" {
		return nil, fmt.Errorf("disconnected")
	}
	job, err := r.fakeCaptionRuntime.wait(ctx, id)
	if r.state == "execution-mismatch" {
		job.ResultMeta["tier"] = "wrong"
	}
	return job, err
}
func (r *observedRuntime) fetch(ctx context.Context, ref string) ([]byte, error) {
	switch r.state {
	case "result-fetch-failed":
		return nil, fmt.Errorf("unavailable")
	case "result-decode-failed":
		return []byte("malformed"), nil
	case "result-identity-failed":
		return []byte(`{"caption":"wrong model","backend":"fixture","model":"other"}`), nil
	}
	return r.fakeCaptionRuntime.fetch(ctx, ref)
}
func TestCaptionReceiptTracksAcceptedJobThroughFailure(t *testing.T) {
	corpus, _, dir, err := loadCaptionCorpus(frozenCaptionCorpusPath(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{"wait-failed", "execution-mismatch", "result-fetch-failed", "result-decode-failed", "result-identity-failed"} {
		t.Run(failure, func(t *testing.T) {
			run := &captionModelRun{}
			runtime := &observedRuntime{fakeCaptionRuntime: &fakeCaptionRuntime{model: "fixture"}, path: filepath.Join(t.TempDir(), "run.json"), state: failure}
			_, err := runCaptionTaskSet(context.Background(), runtime, corpus, dir, captionModelReady{ID: "fixture"}, "caption", run, runtime.path)
			if err == nil || len(run.Tasks) != 1 || run.Tasks[0].State != failure || runtime.submits != 1 {
				t.Fatalf("receipt %#v, err %v", run.Tasks, err)
			}
			var saved captionModelRun
			if json.Unmarshal(runtime.snapshot, &saved) != nil || len(saved.Tasks) != 1 || saved.Tasks[0].State != "accepted" || saved.Tasks[0].JobID != "job-1" {
				t.Fatalf("cannot recover accepted job during wait: %s", runtime.snapshot)
			}
		})
	}
}
func TestInvalidQualityRequestsNeverSubmit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := "caption-compare " + path
	for _, tc := range []struct{ args, error string }{
		{"", "exactly two"}, {" --models x,x", "must differ"}, {" --models x,../bad", "invalid model id"}, {" --models x,y", "--out-dir"}, {" --models x,y --out-dir " + dir, "exactly five"},
	} {
		clitest.Check(t, Register, http.NotFoundHandler(), cmd+tc.args, tc.error)
	}
	for _, tc := range []struct{ value, want string }{
		{"no", "syntax error"}, {`{"cases":[{"input":"empty"}]}`, "empty or exceeds"}, {strings.Repeat(" ", (2<<20)+1), "manifest exceeds"},
	} {
		if err := os.WriteFile(path, []byte(tc.value), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "empty"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := buildUpload(path, ""); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %s, got %v", tc.want, err)
		}
	}
}
func TestCaptionPreflightNeedsInstalledVerifiedComposition(t *testing.T) {
	for _, tc := range []struct {
		installed    bool
		digest, want string
	}{
		{false, "", "not installed"}, {true, "", "no verified composition"}, {true, strings.Repeat("z", 64), "not hexadecimal"},
	} {
		mux := http.NewServeMux()
		clitest.Unary(t, mux, models.ModelsServiceGetModelProcedure, &m.GetModelRequest{Id: "sky", VerifyComposition: true}, &m.GetModelResponse{Model: &m.Model{Id: "sky", Install: &m.InstallState{Installed: tc.installed}}, VerifiedCompositionSha256: tc.digest})
		_, err := preflightCaptionModel(context.Background(), cliapptest.NewTestApp(t, mux), "sky")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("wanted %s, got %v", tc.want, err)
		}
	}
}
func TestEvaluationSubmissionErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status      int
		reply, want string
	}{
		{422, "invalid corpus", "invalid corpus"}, {202, `{}`, "omitted job identity"}, {202, "invalid", "syntax error"},
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v1/quality/evaluate", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.reply) })
		clitest.Check(t, Register, mux, "evaluate "+path, tc.want)
	}
}
