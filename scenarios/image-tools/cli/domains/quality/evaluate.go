package quality

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	qualityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/quality"
	qualityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/quality/quality_v1connect"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/cli/internal/jobstate"
)

func evaluateCommand(core *cliapp.ScenarioApp, ctx cliapp.RunContext) error {
	commandCtx, stopOnSignal := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopOnSignal()
	report, err := evaluate(commandCtx, core, ctx.Positional("manifest"), ctx.Flag("baseline"))
	if err != nil {
		return err
	}
	if path := ctx.Flag("out"); path != "" {
		b, err := protojson.MarshalOptions{Indent: "  "}.Marshal(report)
		if err != nil {
			return err
		}
		if err = os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			return err
		}
	}
	lines := []string{fmt.Sprintf("%d cases; complete=%t; promotion eligible=%t", len(report.Cases), report.Complete, report.PromotionEligible), "job: " + report.JobId, "report: " + report.ResultRef}
	for _, v := range report.Violations {
		lines = append(lines, fmt.Sprintf("%s %s: %s", v.CaseId, v.Metric, v.Reason))
	}
	if err := cliapp.RenderProtoList(ctx, report, cliapp.ListReport{Summary: []string{fmt.Sprintf("Quality gate passed=%t (%s)", report.Passed, report.Operation)}, Results: lines}); err != nil {
		return err
	}
	if !report.Passed && !ctx.BoolFlag("report-only") {
		return fmt.Errorf("quality gate failed with %d violation(s); report retained at %s", len(report.Violations), report.ResultRef)
	}
	return nil
}

func evaluate(ctx context.Context, core *cliapp.ScenarioApp, manifestPath, baselinePath string) (*qualityv1.EvaluationReport, error) {
	body, contentType, err := buildUpload(manifestPath, baselinePath)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	defer os.Remove(body.Name())
	hc, base := cliapp.NewConnectHTTPClientWithTimeout(core, 0)
	base = strings.TrimRight(base, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/quality/evaluate", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	if resp.StatusCode != http.StatusAccepted {
		return nil, fmt.Errorf("quality submission (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	sub := &qualityv1.SubmitEvaluationResponse{}
	if err := protojson.Unmarshal(raw, sub); err != nil {
		return nil, err
	}
	if sub.JobId == "" {
		return nil, fmt.Errorf("quality submission omitted job identity")
	}
	return waitReport(ctx, core, sub.JobId, qualityconnect.NewQualityServiceClient(hc, base))
}

func waitReport(ctx context.Context, core *cliapp.ScenarioApp, id string, client qualityconnect.QualityServiceClient) (*qualityv1.EvaluationReport, error) {
	finished, err := jobstate.Wait(ctx, core, id)
	if err != nil {
		if ctx.Err() != nil {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			job, cancelErr := cancelCaptionJob(cleanupCtx, core, id)
			cancel()
			return nil, fmt.Errorf("quality job %s interrupted; cancellation cleanup state=%s: %w", id, jobState(job), errors.Join(err, cancelErr))
		}
		return nil, fmt.Errorf("wait quality job %s: %w (resume with image-tools jobs wait %s)", id, err, id)
	}
	job := finished.GetJob()
	if job.GetState() != jobsv1.JobState_JOB_STATE_SUCCEEDED {
		return nil, fmt.Errorf("quality job %s: %s", id, job.GetError())
	}
	return readReport(ctx, client, id)
}

func readReport(ctx context.Context, client qualityconnect.QualityServiceClient, id string) (*qualityv1.EvaluationReport, error) {
	report, err := client.GetEvaluationReport(ctx, connect.NewRequest(&qualityv1.GetEvaluationReportRequest{JobId: id}))
	if err != nil {
		return nil, fmt.Errorf("read quality report: %w", err)
	}
	if report.Msg.GetJobId() != id {
		return nil, fmt.Errorf("quality report identity %q does not match job %q", report.Msg.GetJobId(), id)
	}
	return report.Msg, nil
}

func jobState(job *jobsv1.Job) string {
	if job == nil {
		return "unknown"
	}
	return job.GetState().String()
}

// Use a bounded temporary upload spool rather than retaining a 64-image set
// twice in memory. Paths exist only on the client; API fields are opaque IDs.
func buildUpload(manifestPath, baselinePath string) (*os.File, string, error) {
	spool, err := os.CreateTemp("", "image-quality-*.multipart")
	if err != nil {
		return nil, "", err
	}
	failed := true
	defer func() {
		if failed {
			spool.Close()
			os.Remove(spool.Name())
		}
	}()
	mw := multipart.NewWriter(&spoolWriter{file: spool, left: 256 << 20})
	if err = writeEvaluation(mw, manifestPath, baselinePath); err != nil {
		return nil, "", err
	}
	if err = mw.Close(); err != nil {
		return nil, "", err
	}
	if _, err = spool.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	failed = false
	return spool, mw.FormDataContentType(), nil
}

// Stop as soon as the corpus exceeds the submission limit, before filling
// the temporary filesystem with an upload that the server cannot accept.
type spoolWriter struct {
	file *os.File
	left int
}

func (s *spoolWriter) Write(p []byte) (int, error) {
	if len(p) > s.left {
		return 0, fmt.Errorf("output set exceeds 256 MiB; split the corpus")
	}
	n, err := s.file.Write(p)
	s.left -= n
	return n, err
}

func readJSONFile(path, kind string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (limit<<20)+1))
	if int64(len(b)) > limit<<20 {
		return nil, fmt.Errorf("%s exceeds %d MiB", kind, limit)
	}
	return b, err
}

func writeEvaluation(mw *multipart.Writer, manifestPath, baselinePath string) error {
	raw, err := readJSONFile(manifestPath, "manifest", 2)
	if err != nil {
		return err
	}
	m := &qualityv1.EvaluationManifest{}
	if err = protojson.Unmarshal(raw, m); err != nil {
		return err
	}
	if err = uploadAssets(mw, m, filepath.Dir(manifestPath)); err != nil {
		return err
	}
	encoded, err := protojson.Marshal(m)
	if err != nil {
		return err
	}
	if err = mw.WriteField("manifest", string(encoded)); err != nil {
		return err
	}
	if baselinePath == "" {
		return nil
	}
	b, err := readJSONFile(baselinePath, "baseline", 4)
	if err != nil {
		return err
	}
	return mw.WriteField("baseline", string(bytes.TrimSpace(b)))
}

func uploadAssets(mw *multipart.Writer, m *qualityv1.EvaluationManifest, dir string) error {
	parts := map[string]string{}
	for _, c := range m.Cases {
		for _, field := range []*string{&c.Input, &c.Reference, &c.Output} {
			if *field == "" {
				continue
			}
			path := filepath.Clean(*field)
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			if _, ok := parts[path]; !ok {
				key := fmt.Sprintf("asset_%d", len(parts))
				if err := writeAsset(mw, key, path); err != nil {
					return err
				}
				parts[path] = key
			}
			*field = parts[path]
		}
	}
	return nil
}

func writeAsset(mw *multipart.Writer, key, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	part, err := mw.CreateFormFile(key, filepath.Base(path))
	if err != nil {
		return err
	}
	n, err := io.Copy(part, io.LimitReader(f, (32<<20)+1))
	if err != nil {
		return err
	}
	if n == 0 || n > 32<<20 {
		return fmt.Errorf("image %s is empty or exceeds 32 MiB", path)
	}
	return nil
}
