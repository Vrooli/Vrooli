package deployments

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/targetmodel"
	pipeline "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type InstallerStage struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// Never send the preflight inputs, builder paths or raw logs to the browser.
type PrivateInstaller struct {
	Unavailable []string         `json:"unavailable,omitempty"`
	Starting    []string         `json:"starting,omitempty"`
	Deferred    []string         `json:"deferred,omitempty"`
	ID          string           `json:"id,omitempty"`
	State       string           `json:"state"`
	Target      string           `json:"target,omitempty"`
	StartedAt   *time.Time       `json:"started_at,omitempty"`
	EndedAt     *time.Time       `json:"ended_at,omitempty"`
	Stages      []InstallerStage `json:"stages,omitempty"`
	Issue       string           `json:"issue,omitempty"`
	Remedy      string           `json:"remedy,omitempty"`
	File        string           `json:"file,omitempty"`
	Bytes       int64            `json:"bytes,omitempty"`
	SHA256      string           `json:"sha256,omitempty"`
}

// MatchesDesktop checks a builder response against the OS and architecture
// selected by this website request, including jobs recovered after a lost reply.
func (b PrivateInstaller) MatchesDesktop(platform string) bool {
	if b.Target == "" {
		return b.State == "starting" || b.State == "unconfirmed" || b.State == "expired"
	}
	os, arch, err := targetmodel.ProjectDesktopPlatform(b.Target)
	return err == nil && os == platform && arch == targetmodel.DesktopArchAMD64
}

var installerStates = map[shared.StageStatus]string{
	shared.StageStatus_STAGE_STATUS_PENDING:   "queued",
	shared.StageStatus_STAGE_STATUS_RUNNING:   "running",
	shared.StageStatus_STAGE_STATUS_SKIPPED:   "skipped",
	shared.StageStatus_STAGE_STATUS_COMPLETED: "completed",
	shared.StageStatus_STAGE_STATUS_FAILED:    "failed",
	shared.StageStatus_STAGE_STATUS_CANCELLED: "cancelled",
}

func (c *DesktopPackagerClient) InspectInstaller(ctx context.Context, app, key, id string, requested time.Time) (PrivateInstaller, error) {
	base, err := c.endpoint(ctx, "")
	if err != nil {
		return PrivateInstaller{}, err
	}
	client := pipelineconnect.NewPipelineServiceClient(c.httpClient, base)
	if id == "" {
		return findPrivateJob(ctx, client, app, key, requested)
	}
	response, err := client.Get(ctx, connect.NewRequest(&pipeline.PipelineGetRequest{PipelineId: id}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return PrivateInstaller{ID: id, State: "expired", Remedy: "The builder no longer has this job. Make a fresh installer."}, nil
		}
		return PrivateInstaller{}, err
	}
	return installerFromResponse(response, app, key, id)
}

// A lost start response can be recovered after packaging finishes. Keep
// the same digest for a device report whichever lookup found the job.
func installerFromResponse(response *connect.Response[pipeline.PipelineStatus], app, key, id string) (PrivateInstaller, error) {
	out, err := installerFromPipeline(response.Msg, app, key, id)
	if digest := response.Header().Get("X-Vrooli-Artifact-SHA256"); out.State == "completed" && installerHash.MatchString(digest) {
		out.SHA256 = digest
		if n, err := strconv.ParseInt(response.Header().Get("X-Vrooli-Artifact-Bytes"), 10, 64); err == nil && n > 0 {
			out.Bytes = n
		}
	}
	return out, err
}

// Recover a lost start reply without sending another build. A list entry
// alone never proves identity. Read only jobs near the reservation and demand
// the exact idempotency key and private configuration before offering a file.
func findPrivateJob(ctx context.Context, client pipelineconnect.PipelineServiceClient, app, key string, requested time.Time) (PrivateInstaller, error) {
	if time.Since(requested) < 30*time.Second {
		return PrivateInstaller{State: "starting", StartedAt: &requested}, nil
	}
	jobs, err := client.List(ctx, connect.NewRequest(&pipeline.PipelineListRequest{ScenarioName: &app, Limit: proto.Int32(12), Since: timestamppb.New(requested.Add(-time.Minute))}))
	if err != nil {
		return PrivateInstaller{}, err
	}
	for _, job := range jobs.Msg.GetPipelines() {
		if job.GetScenarioName() != app || job.GetCreatedAt().AsTime().After(requested.Add(2*time.Minute)) {
			continue
		}
		id := job.GetPipelineId()
		match, err := client.Get(ctx, connect.NewRequest(&pipeline.PipelineGetRequest{PipelineId: id}))
		if err != nil {
			if connect.CodeOf(err) == connect.CodeNotFound {
				continue
			}
			return PrivateInstaller{}, err
		}
		if match.Msg.GetIdempotencyKey() == privateBuildKey(key) {
			return installerFromResponse(match, app, key, id)
		}
	}
	return PrivateInstaller{State: "unconfirmed", StartedAt: &requested, Remedy: "No matching job appeared in recent builds. Check the builder’s history before starting again."}, nil
}

var desktopTarget = regexp.MustCompile(`^(linux|win|windows|mac|macos)-(amd64|arm64)$`)
var jobID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var serviceID = regexp.MustCompile(`^[a-z0-9][a-z0-9-:]{0,127}$`)
var installerHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

func installerFromPipeline(s *pipeline.PipelineStatus, app, key, id string) (PrivateInstaller, error) {
	c := s.GetConfig()
	targets := c.GetPlatformTargets()
	if c.GetScenarioName() != "" && c.GetScenarioName() != app || !jobID.MatchString(id) || s.GetPipelineId() != id || s.GetScenarioName() != app || s.GetIdempotencyKey() != privateBuildKey(key) ||
		len(targets) != 1 || !desktopTarget.MatchString(targets[0]) || c.GetLocationMode() != "staging" || c.GetArtifactTrustMode() != "development-local" ||
		c.GetPublish() || c.GetDeploy() != nil || c.GetDistribute() || c.GetSign() {
		return PrivateInstaller{}, errors.New("private installer job does not match this request")
	}
	out := PrivateInstaller{ID: id, State: installerStates[s.GetStatus()], Target: targets[0]}
	if out.State == "" {
		return PrivateInstaller{}, errors.New("unknown private installer state")
	}
	if s.GetStartedAt().IsValid() {
		t := s.GetStartedAt().AsTime()
		out.StartedAt = &t
	}
	if s.GetCompletedAt().IsValid() {
		t := s.GetCompletedAt().AsTime()
		out.EndedAt = &t
	}
	for _, stage := range s.GetStageOrder() {
		name := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(stage.String(), "STAGE_NAME_"), "_", "-"))
		record := s.GetStages()[name]
		state := installerStates[record.GetStatus()]
		if record == nil {
			state = "queued"
			if s.GetCurrentStage() == stage && out.State == "running" {
				state = "running"
			}
		}
		out.Stages = append(out.Stages, InstallerStage{ID: name, State: state})
	}
	if out.State == "failed" {
		out.Issue, out.Remedy = installerIssue(s.GetCurrentStage(), s.GetError())
	}
	if out.State == "completed" {
		path := strings.ReplaceAll(s.GetFinalArtifacts()[out.Target], "\\", "/")
		ext := map[string]string{"linux": ".AppImage", "win": ".exe", "windows": ".exe", "mac": ".dmg", "macos": ".dmg"}[strings.Split(out.Target, "-")[0]]
		if len(s.GetFinalArtifacts()) != 1 || strings.ContainsAny(path, "\r\n") || filepath.Ext(path) != ext || s.GetStages()["build"].GetStatus() != shared.StageStatus_STAGE_STATUS_COMPLETED {
			out.State = "expired"
			out.Remedy = "No matching installer was recorded. Check the packaging target before building again."
		} else {
			out.File = filepath.Base(path)
			for _, check := range s.GetStages()["preflight"].GetDetails().GetPreflight().GetReady().GetDetails() {
				id := check.GetServiceId()
				switch {
				case check.GetReady(), !serviceID.MatchString(id):
					continue
				case check.GetSkipped():
					out.Deferred = append(out.Deferred, id)
				case check.GetMessage() == "starting" && check.ExitCode == nil:
					out.Starting = append(out.Starting, id)
				default:
					out.Unavailable = append(out.Unavailable, id)
				}
			}
			sort.Strings(out.Unavailable)
			sort.Strings(out.Starting)
			sort.Strings(out.Deferred)
		}
	}
	return out, nil
}

func installerIssue(stage shared.StageName, detail string) (string, string) {
	text := strings.ToLower(detail)
	switch {
	case strings.Contains(text, "no space left") || strings.Contains(text, "disk space"):
		return "storage", "Free space on the build host, then try again."
	case strings.Contains(text, "checksum") || strings.Contains(text, "digest mismatch"):
		return "integrity", "A file changed. Stage the verified resource files again before rebuilding."
	case strings.Contains(text, "resource_artifact_root") || strings.Contains(text, "missing resource artifact"):
		return "resources", "Stage the required resource release on the builder with vrooli-dist, then retry."
	case strings.Contains(text, "device-control/resources/host-tools"):
		return "host-tools", "Stage Device Control’s Android and media tools on the build host, then verify them with make -C scenarios/device-control host-tools-verify."
	case strings.Contains(text, "outside peers/"):
		return "manifest", "An embedded service was assigned another app’s files. Refresh the desktop bundle manifest before rebuilding."
	case strings.Contains(text, "required embedded peer input"):
		return "assets", "An embedded service is missing a required file. Check the bundle stage log and prepare that service’s desktop assets."
	case strings.Contains(text, "feature exports") || strings.Contains(text, "manifest failed validation"):
		return "manifest", "Check the dependency analyzer’s bundle manifest. Every embedded feature needs its owner service."
	case strings.Contains(text, "icon"):
		return "icon", "Check the app icon in the listing and replace a missing or placeholder image."
	case strings.Contains(text, "timeout") || strings.Contains(text, "deadline exceeded"):
		return "timeout", "A build step timed out. Check builder capacity and the stage log before retrying."
	case stage == shared.StageName_STAGE_NAME_RESOLVE_DEPLOYMENT:
		return "dependencies", "Check the dependency plan and any required bundled resources."
	case stage == shared.StageName_STAGE_NAME_BUNDLE:
		return "bundle", "Check the app’s built UI and the services in its bundle manifest."
	case stage == shared.StageName_STAGE_NAME_PREFLIGHT:
		return "preflight", "Check the package prerequisites and configuration on the build host."
	case stage == shared.StageName_STAGE_NAME_GENERATE:
		return "wrapper", "Check the app metadata and desktop template on the builder."
	default:
		return "packaging", "Check the build log and packaging tools before retrying."
	}
}

// Forward exactly the verified caller's proof to one discovered loopback
// procedure. A completed build remains visible without download permission.
func (c *DesktopPackagerClient) InstallerFile(r *http.Request, auth authn.Config, b *PrivateInstaller, download bool) (*http.Response, error) {
	if b.State != "completed" || b.File == "" || !jobID.MatchString(b.ID) || !desktopTarget.MatchString(b.Target) {
		return nil, errors.New("installer unavailable")
	}
	operation := "inspect"
	if download {
		operation = "download"
	}
	procedure := "/api/v1/desktop/installers/" + b.ID + "/" + b.Target + "/" + operation
	client, err := auth.LocalReadClient(r, "scenario-to-desktop", procedure, func(ctx context.Context, _ string) (string, error) { return c.endpoint(ctx, "") })
	if err != nil {
		b.restricted()
		return nil, nil
	}
	resp, err := client.PostBound(r.Context())
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		b.restricted()
	case http.StatusGone, http.StatusNotFound:
		b.State, b.Remedy = "expired", "The installer is no longer available from the builder. Make a fresh copy."
	case http.StatusConflict:
		b.State, b.Remedy = "changed", "The file no longer matches the build. Download is blocked. Make a fresh copy."
	case http.StatusOK:
		hash := resp.Header.Get("X-Vrooli-Artifact-SHA256")
		size, err := strconv.ParseInt(resp.Header.Get("X-Vrooli-Artifact-Bytes"), 10, 64)
		if (b.SHA256 != "" && hash != b.SHA256) || (b.Bytes > 0 && b.Bytes != size) {
			b.State, b.Remedy = "changed", "The file differs from the completed build. Make a fresh copy."
			break
		}
		if err == nil && size > 0 && (!download || resp.ContentLength == size) && installerHash.MatchString(hash) {
			b.SHA256, b.Bytes = hash, size
			return resp, nil
		}
	}
	closeErr := resp.Body.Close()
	if b.State != "completed" {
		return nil, closeErr
	}
	return nil, errors.Join(errors.New("installer could not be verified"), closeErr)
}

func (b *PrivateInstaller) restricted() {
	b.SHA256, b.Bytes = "", 0
	b.State, b.Remedy = "restricted", "The build finished. Open this page in a local session with desktop builder read access to verify and download it."
}
