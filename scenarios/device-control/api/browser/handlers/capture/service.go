package capture

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"buf.build/go/protovalidate"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserinteraction/viewport"
	coredb "github.com/vrooli/api-core/database"
	apiidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/workflows"
	repocontract "github.com/vrooli/repo-contract-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	actionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basebase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	workflowsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/media"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// service implements captureconnect.CaptureServiceHandler.
type service struct {
	deps      Deps
	validator protovalidate.Validator
}

// writeCaptureArtifactSummary makes the response artifact contract durable in
// the exported result.json, including the canonical screenshot selection.
func writeCaptureArtifactSummary(outDir string, artifacts []*capturev1.CaptureArtifact) error {
	path := filepath.Join(outDir, "result.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read result.json: %w", err)
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("parse result.json: %w", err)
	}
	summaries := make([]map[string]any, 0, len(artifacts))
	for _, artifact := range artifacts {
		summary := map[string]any{"type": artifact.GetType().String(), "path": artifact.GetPath(), "size_bytes": artifact.GetSizeBytes(), "metadata": artifact.GetMetadata(), "primary": artifact.GetPrimary()}
		summaries = append(summaries, summary)
		if artifact.GetPrimary() {
			result["primary_artifact_path"] = artifact.GetPath()
		}
	}
	result["capture_artifacts"] = summaries
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("encode result.json: %w", err)
	}
	return os.WriteFile(path, append(encoded, '\n'), 0o644)
}

var (
	scenarioSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	truthyValues   = map[string]struct{}{"true": {}, "1": {}, "yes": {}}
)

// Capture loads a URL once and produces every requested artifact from
// that one session. Contract: plan
// bas-phase-2-connect-rpc-captureservice-handler-side-by-side-chi-mount §8.
func (s *service) Capture(
	ctx context.Context,
	req *connect.Request[capturev1.CaptureRequest],
) (*connect.Response[capturev1.CaptureResponse], error) {
	start := s.deps.Now()
	if s.deps.ServiceAdmission != nil {
		authorization := strings.TrimSpace(req.Header().Get("Authorization"))
		if authorization != "" {
			principal, release, authErr := s.deps.ServiceAdmission.Admit(ctx, req.Header())
			if authErr != nil {
				if s.deps.ServiceAdmission.IsLimitError(authErr) {
					limited := connect.NewError(connect.CodeResourceExhausted, authErr)
					var retry interface{ RetryAfter() time.Duration }
					if errors.As(authErr, &retry) && retry.RetryAfter() > 0 {
						seconds := (retry.RetryAfter() + time.Second - 1) / time.Second
						limited.Meta().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
					}
					return nil, limited
				}
				return nil, connect.NewError(connect.CodeUnauthenticated, authErr)
			}
			defer release()
			ctx = apiidentity.WithPrincipal(ctx, principal)
			ctx = monetization.WithUserIdentity(ctx, "")
			ctx = monetization.WithSnapshot(ctx, nil)
		} else if monetization.UserIdentityFromContext(ctx) == "" && !operator.Local(ctx) {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("private owner or capture service credential required"))
		}
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetRequestToken()) != "" {
		token, tokenErr := NormalizeRequestToken(msg.GetRequestToken())
		if tokenErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, tokenErr)
		}
		if token != msg.GetRequestToken() {
			msg = proto.Clone(msg).(*capturev1.CaptureRequest)
			msg.RequestToken = token
		}
	}
	if coredb.IsTestMode(ctx) {
		scoped, err := s.forLease(ctx, msg.GetOutDir())
		if err != nil {
			return nil, err
		}
		s = scoped
	}
	plan, err := s.prepareCapture(ctx, msg)
	if err != nil {
		return nil, err
	}

	if isDryRun(req.Header().Get("X-Dry-Run")) {
		return dryRunResponse(msg, plan)
	}
	var operation *CaptureRequestRecord
	if strings.TrimSpace(msg.GetRequestToken()) != "" {
		if s.deps.RequestStore == nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("capture request idempotency store is unavailable"))
		}
		token, tokenErr := NormalizeRequestToken(msg.GetRequestToken())
		if tokenErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, tokenErr)
		}
		clone := proto.Clone(msg).(*capturev1.CaptureRequest)
		clone.RequestToken = ""
		canonical, marshalErr := (proto.MarshalOptions{Deterministic: true}).Marshal(clone)
		if marshalErr != nil {
			return nil, connect.NewError(connect.CodeInternal, marshalErr)
		}
		digest := sha256.Sum256(canonical)
		reserved, _, reserveErr := s.deps.RequestStore.Create(ctx, CaptureRequestRecord{
			RequestToken: token,
			RequestHash:  hex.EncodeToString(digest[:]),
			ExecutionID:  uuid.NewString(),
		})
		if errors.Is(reserveErr, ErrRequestTokenConflict) {
			return nil, connect.NewError(connect.CodeAlreadyExists, reserveErr)
		}
		if reserveErr != nil {
			return nil, connect.NewError(connect.CodeInternal, reserveErr)
		}
		operation = &reserved
		if reserved.State == "completed" {
			var replay capturev1.CaptureResponse
			if err := protojson.Unmarshal([]byte(reserved.ResponseJSON), &replay); err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode stored capture response: %w", err))
			}
			return connect.NewResponse(&replay), nil
		}
		if reserved.State == "failed" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(reserved.Error))
		}
		plan.outDir = filepath.Join(s.deps.CapturesRoot, "requests", reserved.ExecutionID)
		if err := os.MkdirAll(plan.outDir, 0o755); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("prepare idempotent capture artifact directory: %w", err))
		}
	}

	releaseEvidence := retention.BeginEvidenceActivity(filepath.Clean(plan.outDir))
	defer releaseEvidence()
	adhocReq, err := buildAdhocRequest(plan.resolvedURL, msg, plan.width, plan.height, plan.interaction)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if plan.projectRoot != "" {
		adhocReq.Parameters.ProjectRoot = &plan.projectRoot
	}
	readiness := s.resolveCaptureReadiness(ctx, msg, adhocReq)
	opts := captureExecutionOptions(plan.captures, msg)
	var execution captureExecution
	if operation != nil {
		execution, err = s.executeCaptureWithReservedID(ctx, adhocReq, opts, plan.outDir, operation.ExecutionID)
	} else {
		execution, err = s.executeCapture(ctx, adhocReq, opts, plan.outDir)
	}
	if err != nil {
		if operation != nil {
			s.markRequestFailedIfTerminal(ctx, operation.RequestToken, operation.ExecutionID)
		}
		return nil, err
	}
	artifacts, inline, err := s.materializeCaptureArtifacts(ctx, msg, plan.captures, execution)
	if err != nil {
		return nil, err
	}
	inline.accessibilityJSON = s.readInlineAccessibility(msg, execution.outDir)
	duration := s.deps.Now().Sub(start).Milliseconds()
	timing := s.captureReadinessTiming(execution.outDir, readiness.selected)
	response := &capturev1.CaptureResponse{
		ExecutionId:       execution.id,
		OutDir:            execution.outDir,
		Artifacts:         artifacts,
		DurationMs:        duration,
		AccessibilityJson: inline.accessibilityJSON,
		Readiness: captureReadinessDiagnosticsWithTiming(msg.GetWaitFor(), readiness.selected,
			readiness.outcome(timing), duration, readiness.fallbackReason, readiness.declaredResolution, timing),
	}
	response.Readiness.PostReadinessDelayMs = msg.GetPostReadinessDelayMs()
	if operation != nil {
		encoded, marshalErr := protojson.Marshal(response)
		if marshalErr != nil {
			return nil, connect.NewError(connect.CodeInternal, marshalErr)
		}
		if err := s.deps.RequestStore.Complete(ctx, operation.RequestToken, string(encoded)); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	return connect.NewResponse(response), nil
}

func (s *service) GetCaptureByRequestToken(ctx context.Context, req *connect.Request[capturev1.GetCaptureByRequestTokenRequest]) (*connect.Response[capturev1.GetCaptureByRequestTokenResponse], error) {
	if s.deps.ServiceAdmission != nil {
		if strings.TrimSpace(req.Header().Get("Authorization")) != "" {
			principal, err := s.deps.ServiceAdmission.Authenticate(ctx, req.Header())
			if err == nil && principal.Subject == "experience-manager-bas-capture" && principal.Audience == "scenario-authenticator:device-control" && len(principal.Scopes) == 1 && principal.Scopes[0] == "device-control:capture" {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("BAS capture-only service identity cannot read capture history"))
			}
		}
		if monetization.UserIdentityFromContext(ctx) == "" && !operator.Local(ctx) {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("private owner required for capture history"))
		}
	}
	if s.deps.RequestStore == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("capture request lookup is unavailable"))
	}
	token, err := NormalizeRequestToken(req.Msg.GetRequestToken())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	record, err := s.deps.RequestStore.Get(ctx, token)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("capture request token was not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &capturev1.GetCaptureByRequestTokenResponse{ExecutionId: record.ExecutionID}
	switch record.State {
	case "in_progress":
		response.State = capturev1.GetCaptureByRequestTokenResponse_STATE_IN_PROGRESS
	case "completed":
		response.State = capturev1.GetCaptureByRequestTokenResponse_STATE_COMPLETED
		response.Capture = &capturev1.CaptureResponse{}
		if err := protojson.Unmarshal([]byte(record.ResponseJSON), response.Capture); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode stored capture response: %w", err))
		}
	case "failed":
		response.State = capturev1.GetCaptureByRequestTokenResponse_STATE_FAILED
		response.Error = record.Error
	default:
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("unknown capture request state %q", record.State))
	}
	return connect.NewResponse(response), nil
}

type captureExecutionReader interface {
	GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
	WaitForExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
}

func (s *service) executeWorkflow(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *workflow.ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error) {
	principal, ok := apiidentity.PrincipalFromContext(ctx)
	if ok && principal.Verified && principal.Kind == apiidentity.ActorService &&
		principal.Subject == "experience-manager-bas-capture" &&
		principal.Issuer == "scenario-authenticator" &&
		principal.Audience == "scenario-authenticator:device-control" &&
		len(principal.Scopes) == 1 && principal.Scopes[0] == "device-control:capture" {
		executor, supported := s.deps.Executor.(systemCaptureExecutor)
		if !supported {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("system capture execution path is unavailable"))
		}
		return executor.ExecuteSystemCaptureAdhocWorkflowAPIWithOptions(ctx, req, opts)
	}
	return s.deps.Executor.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, opts)
}

// executeCaptureWithReservedID resumes a prior token claim by looking up its
// preallocated execution identity before deciding whether it needs to start a
// workflow. The execution owner enforces ID uniqueness, so concurrent retries
// cannot create a second execution for the same request token.
func (s *service) executeCaptureWithReservedID(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *workflow.ExecuteOptions, outDir, rawID string) (captureExecution, error) {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return captureExecution{}, fmt.Errorf("invalid reserved capture execution identity")
	}
	reader, ok := s.deps.Executor.(captureExecutionReader)
	if !ok {
		return captureExecution{}, connect.NewError(connect.CodeUnavailable, errors.New("execution lookup is required for idempotent captures"))
	}
	var latest *database.ExecutionIndex
	latest, err = reader.GetExecution(ctx, id)
	if errors.Is(err, database.ErrNotFound) {
		opts.ExecutionID = &id
		req.WaitForCompletion = false
		started, startErr := s.executeWorkflow(ctx, req, opts)
		if startErr != nil {
			// Concurrent duplicate submissions can race between lookup and start.
			// The execution UUID is unique, so if the other request won, join it.
			latest, lookupErr := reader.GetExecution(ctx, id)
			if lookupErr != nil {
				return captureExecution{}, startErr
			}
			if latest == nil {
				return captureExecution{}, startErr
			}
		} else if started.GetExecutionId() != id.String() {
			return captureExecution{}, connect.NewError(connect.CodeInternal, errors.New("execution owner returned a different reserved identity"))
		}
	} else if err != nil {
		return captureExecution{}, err
	}
	latest, err = reader.WaitForExecution(ctx, id)
	if err != nil {
		return captureExecution{}, err
	}
	if latest == nil {
		return captureExecution{}, connect.NewError(connect.CodeInternal, errors.New("execution owner returned an empty capture result"))
	}
	if latest.Status != database.ExecutionStatusCompleted {
		failure := strings.TrimSpace(latest.ErrorMessage)
		if failure == "" {
			failure = latest.Status
		}
		return captureExecution{}, connect.NewError(connect.CodeInternal, fmt.Errorf("capture execution %s finished %s: %s", id, latest.Status, failure))
	}
	if err := s.deps.Executor.ExportToFolder(ctx, id, outDir, s.deps.Storage); err != nil {
		return captureExecution{}, connect.NewError(connect.CodeInternal, fmt.Errorf("export artifacts: %w", err))
	}
	return captureExecution{id: id.String(), uuid: id, outDir: outDir}, nil
}

func (s *service) markRequestFailedIfTerminal(ctx context.Context, token, rawID string) {
	if s.deps.RequestStore == nil {
		return
	}
	reader, ok := s.deps.Executor.(captureExecutionReader)
	if !ok {
		return
	}
	id, err := uuid.Parse(rawID)
	if err != nil {
		return
	}
	latest, err := reader.GetExecution(ctx, id)
	if err != nil || latest == nil {
		return
	}
	if latest.Status == database.ExecutionStatusFailed || latest.Status == database.ExecutionStatusCancelled {
		detail := strings.TrimSpace(latest.ErrorMessage)
		if detail == "" {
			detail = latest.Status
		}
		_ = s.deps.RequestStore.Fail(ctx, token, detail)
	}
}

type capturePlan struct {
	resolvedURL string
	projectRoot string
	captures    []capturev1.CaptureType
	width       int32
	height      int32
	outDir      string
	interaction *workflowsv1.WorkflowDefinitionV2
}

type captureReadiness struct {
	selected           string
	fallbackReason     string
	declaredResolution ReadinessResolution
}

func (r captureReadiness) outcome(timing readinessTimelineTiming) string {
	if r.selected == "declared-surface" && timing.outcome != "" {
		return timing.outcome
	}
	return "ready"
}

type captureExecution struct {
	id     string
	uuid   uuid.UUID
	outDir string
}

type captureInlineResults struct {
	accessibilityJSON string
}

func (s *service) forLease(ctx context.Context, requested string) (*service, error) {
	directories := paths.BrowserRoots{Routes: s.deps.FileRoutes}
	root, err := directories.CapturesRoot(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if dir := strings.TrimSpace(requested); dir != "" {
		if !filepath.IsLocal(dir) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a routed capture requires a relative output directory"))
		}
		// A preexisting alias may not redirect a bundle outside the lease.
		target := root
		for _, part := range strings.Split(filepath.Clean(dir), string(filepath.Separator)) {
			target = filepath.Join(target, part)
			info, err := os.Lstat(target)
			if os.IsNotExist(err) {
				break
			}
			if err != nil || !info.IsDir() {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid capture directory"))
			}
		}
	}
	objects, err := storage.ExecutionObjects(ctx, s.deps.Storage, directories)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	bound := *s
	bound.deps.CapturesRoot = root
	bound.deps.Storage = objects
	return &bound, nil
}

func (s *service) prepareCapture(ctx context.Context, msg *capturev1.CaptureRequest) (capturePlan, error) {
	if err := s.validator.Validate(msg); err != nil {
		var invalid *protovalidate.ValidationError
		if errors.As(err, &invalid) {
			return capturePlan{}, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return capturePlan{}, connect.NewError(connect.CodeInternal, fmt.Errorf("validate capture request: %w", err))
	}
	captures, err := normalizeCaptures(msg.GetCaptures())
	if err != nil {
		return capturePlan{}, err
	}
	interaction, err := parseInteractionFlow(msg.GetInteractionFlowJson())
	if err != nil {
		return capturePlan{}, connect.NewError(connect.CodeInvalidArgument, err)
	}
	var projectRoot string
	if interaction != nil {
		// Admission precedes discovery, evidence allocation, and graph
		// composition. Splicing must never drop an authored safety restriction.
		scenario, _, _ := scenarioTarget(msg.GetUrl())
		if err := workflows.CheckPerformanceInteraction(interaction, scenario); err != nil {
			return capturePlan{}, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("interaction_flow_json: %w", err))
		}
		if scenario != "" {
			workflows.BindInstanceNavigation(interaction, localhttp.ScenarioNamespace(scenario))
			projectRoot, err = interactionProjectRoot(scenario)
			if err != nil {
				return capturePlan{}, connect.NewError(connect.CodeFailedPrecondition, err)
			}
		}
	}
	resolvedURL, err := s.resolveURL(ctx, msg.GetUrl(), interaction != nil)
	if err != nil {
		return capturePlan{}, err
	}
	width, height, err := s.resolveEffectiveDimensions(msg, interaction)
	if err != nil {
		return capturePlan{}, err
	}
	outDir, err := resolveCaptureOutDir(s.deps.CapturesRoot, msg.GetOutDir())
	if err != nil {
		return capturePlan{}, err
	}
	return capturePlan{resolvedURL: resolvedURL, projectRoot: projectRoot, captures: captures, width: width, height: height, outDir: outDir, interaction: interaction}, nil
}

// The browser compiler accepts a scenario's bas directory as both its
// selector and scenario root. Only an admitted scenario name can select it.
func interactionProjectRoot(scenario string) (string, error) {
	if !scenarioSlugRE.MatchString(scenario) {
		return "", errors.New("a valid interaction scenario is required")
	}
	root, err := repocontract.ResolveScenarioSourceRoot("device-control", "")
	if err != nil {
		return "", errors.New("interaction project repository is unavailable")
	}
	target, err := repocontract.ResolveScenarioPath(root, scenario)
	if err != nil {
		return "", fmt.Errorf("unknown interaction scenario %q", scenario)
	}
	project := filepath.Join(target, "bas")
	for _, dir := range []string{target, project} {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("interaction project for %q must be a local scenario with a bas directory", scenario)
		}
	}
	return project, nil
}

func (s *service) resolveEffectiveDimensions(msg *capturev1.CaptureRequest, interaction *workflowsv1.WorkflowDefinitionV2) (int32, int32, error) {
	requested := msg.GetDimensions()
	if requested != nil && (requested.Width != nil || requested.Height != nil || requested.Preset != capturev1.DimensionsPreset_DIMENSIONS_PRESET_UNSPECIFIED) {
		return resolveDimensions(requested)
	}
	settings := interaction.GetSettings()
	if settings == nil || (settings.ViewportWidth == nil && settings.ViewportHeight == nil) {
		return resolveDimensions(requested)
	}
	if settings.ViewportWidth == nil || settings.ViewportHeight == nil {
		return 0, 0, connect.NewError(connect.CodeInvalidArgument, errors.New("interaction_flow_json settings.viewport_width and settings.viewport_height must be set together"))
	}

	effective := &capturev1.Dimensions{
		Width:  settings.ViewportWidth,
		Height: settings.ViewportHeight,
	}
	if requested != nil && requested.DeviceScaleFactor != nil {
		effective.DeviceScaleFactor = requested.DeviceScaleFactor
	}
	effectiveRequest := proto.Clone(msg).(*capturev1.CaptureRequest)
	effectiveRequest.Dimensions = effective
	if err := s.validator.Validate(effectiveRequest); err != nil {
		var invalid *protovalidate.ValidationError
		if errors.As(err, &invalid) {
			return 0, 0, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return 0, 0, connect.NewError(connect.CodeInternal, fmt.Errorf("validate inherited workflow dimensions: %w", err))
	}
	return resolveDimensions(effective)
}

func resolveCaptureOutDir(capturesRoot, requested string) (string, error) {
	capturesRoot = strings.TrimSpace(capturesRoot)
	if capturesRoot == "" {
		capturesRoot = filepath.Join(os.TempDir(), "bas-capture")
	}
	outDir := strings.TrimSpace(requested)
	switch {
	case outDir == "":
		return filepath.Join(capturesRoot, uuid.NewString()), nil
	case filepath.IsAbs(outDir):
		return outDir, nil
	}
	// Relative out dirs anchor to the captures root, not the API process's
	// working directory. Reject traversal that would escape it.
	joined := filepath.Join(capturesRoot, outDir)
	rel, err := filepath.Rel(capturesRoot, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("out dir %q escapes the captures root", requested))
	}
	return joined, nil
}

func dryRunResponse(msg *capturev1.CaptureRequest, plan capturePlan) (*connect.Response[capturev1.CaptureResponse], error) {
	execID := "dry-run-" + uuid.NewString()
	artifacts := synthesizeArtifacts(plan.outDir, plan.captures)
	attachArtifactReferences(execID, artifacts)
	return connect.NewResponse(&capturev1.CaptureResponse{
		ExecutionId: execID,
		OutDir:      plan.outDir,
		Artifacts:   artifacts,
		DurationMs:  0,
		DryRun:      true,
		Readiness:   captureReadinessDiagnostics(msg.GetWaitFor(), "generic-navigation", "dry-run", 0, "dry run does not navigate"),
	}), nil
}

func (s *service) resolveCaptureReadiness(ctx context.Context, msg *capturev1.CaptureRequest, adhocReq *basexecution.ExecuteAdhocRequest) captureReadiness {
	readiness := captureReadiness{selected: "generic-navigation"}
	if msg.GetWaitFor() != nil {
		readiness.selected = requestedReadinessStrategy(msg.GetWaitFor())
		return readiness
	}
	if s.deps.ReadinessResolver == nil {
		return readiness
	}
	scenario, route, ok := scenarioTarget(msg.GetUrl())
	if !ok {
		return readiness
	}
	resolution, err := s.deps.ReadinessResolver.ResolveReadinessWaits(ctx, scenario, route)
	if err != nil {
		readiness.fallbackReason = "declared readiness profile unavailable: " + err.Error()
		return readiness
	}
	readiness.declaredResolution = resolution
	if len(resolution.Waits) > 0 {
		appendPostNavigationWaits(adhocReq, resolution.Waits)
		readiness.selected = "declared-surface"
		return readiness
	}
	switch {
	case resolution.ProfileVersion == "":
		readiness.fallbackReason = "declared readiness profile returned no version"
	case !resolution.RouteMatched:
		readiness.fallbackReason = "declared readiness profile does not include the requested route"
	default:
		readiness.fallbackReason = "declared readiness route has no bound required surfaces"
	}
	return readiness
}

func captureExecutionOptions(captures []capturev1.CaptureType, msg *capturev1.CaptureRequest) *workflow.ExecuteOptions {
	opts := &workflow.ExecuteOptions{}
	for _, captureType := range captures {
		switch captureType {
		case capturev1.CaptureType_CAPTURE_TYPE_VIDEO:
			opts.RequiresVideo = true
		case capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE:
			opts.RequiresPerfTrace = true
		case capturev1.CaptureType_CAPTURE_TYPE_ACCESSIBILITY:
			opts.RequiresAccessibility = true
		}
	}
	// Inline accessibility independently drives the AX capture.
	if msg.GetInlineAccessibility() || msg.GetInlineComputedStyle() {
		opts.RequiresAccessibility = true
	}
	return opts
}

func (s *service) executeCapture(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *workflow.ExecuteOptions, outDir string) (captureExecution, error) {
	response, err := s.executeWorkflow(ctx, req, opts)
	if err != nil {
		if errors.Is(err, workflow.ErrWorkflowExecutionCapacity) {
			return captureExecution{}, connect.NewError(connect.CodeResourceExhausted, fmt.Errorf("execute adhoc: %w", err))
		}
		return captureExecution{}, connect.NewError(connect.CodeInternal, fmt.Errorf("execute adhoc: %w", err))
	}
	execID := response.GetExecutionId()
	executionUUID, err := uuid.Parse(execID)
	if err != nil {
		return captureExecution{}, connect.NewError(connect.CodeInternal, fmt.Errorf("invalid execution id %q from executor: %w", execID, err))
	}
	executionOutDir := filepath.Join(outDir, execID)
	if err := s.deps.Executor.ExportToFolder(ctx, executionUUID, executionOutDir, s.deps.Storage); err != nil {
		return captureExecution{}, connect.NewError(connect.CodeInternal, fmt.Errorf("export artifacts: %w", err))
	}
	if response.GetStatus() != basebase.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		status := strings.ToLower(strings.TrimPrefix(response.GetStatus().String(), "EXECUTION_STATUS_"))
		failure := firstNonEmpty(strings.TrimSpace(response.GetError()), strings.TrimSpace(response.GetMessage()), status)
		return captureExecution{}, connect.NewError(connect.CodeInternal, fmt.Errorf("capture execution %s finished %s: %s", execID, status, failure))
	}
	return captureExecution{
		id: execID, uuid: executionUUID, outDir: executionOutDir,
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (s *service) materializeCaptureArtifacts(ctx context.Context, msg *capturev1.CaptureRequest, captures []capturev1.CaptureType, execution captureExecution) ([]*capturev1.CaptureArtifact, captureInlineResults, error) {
	artifacts, err := s.deps.Producers.ProduceAll(captures, execution.outDir)
	if err != nil {
		return nil, captureInlineResults{}, connect.NewError(connect.CodeInternal, fmt.Errorf("harvest artifacts: %w", err))
	}
	width, height, _ := resolveDimensions(msg.GetDimensions()) // validated by prepareCapture
	measureCaptureVideos(ctx, msg, width, height, artifacts, media.ProbeVideo)
	attachArtifactReferences(execution.id, artifacts)
	if err := s.publishCaptureArtifacts(ctx, execution, artifacts); err != nil {
		return nil, captureInlineResults{}, err
	}
	return artifacts, captureInlineResults{}, nil
}

func (s *service) readInlineAccessibility(msg *capturev1.CaptureRequest, outDir string) string {
	if !msg.GetInlineAccessibility() && !msg.GetInlineComputedStyle() {
		return ""
	}
	accessibilityJSON, err := s.deps.InlineAccessibility.readInlineAccessibility(outDir)
	if err != nil && s.deps.Logger != nil {
		s.deps.Logger.WithError(err).Warn("capture: inline accessibility read failed")
	}
	return accessibilityJSON
}

func (s *service) publishCaptureArtifacts(ctx context.Context, execution captureExecution, artifacts []*capturev1.CaptureArtifact) error {
	var failed bool
	for _, artifact := range artifacts {
		if s.deps.Storage == nil {
			break
		}
		if artifact == nil || artifact.GetPath() == "" || artifact.GetMetadata()["unavailable"] == "true" {
			continue
		}
		stored, err := s.deps.Storage.StoreArtifactFromFile(ctx, execution.uuid,
			"capture/"+strings.ToLower(strings.TrimPrefix(artifact.GetType().String(), "CAPTURE_TYPE_")),
			artifact.GetPath(), captureContentType(artifact.GetType(), artifact.GetPath()))
		if err != nil {
			failed = true
			if s.deps.Logger != nil {
				s.deps.Logger.WithError(err).Warn("Capture artifact publication failed")
			}
			break
		}
		if artifact.Metadata == nil {
			artifact.Metadata = map[string]string{}
		}
		artifact.Metadata["view_url"] = stored.URL
		artifact.Metadata["content_type"] = stored.ContentType
	}
	// Preserve any prior receipts even when a later upload failed.
	if err := writeCaptureArtifactSummary(execution.outDir, artifacts); err != nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("write capture artifact summary: %w", err))
	}
	if failed {
		return connect.NewError(connect.CodeUnavailable, errors.New("capture could not publish all artifacts. Check the selected browser evidence store"))
	}
	return nil
}

func (s *service) captureReadinessTiming(outDir, selected string) readinessTimelineTiming {
	timing, err := readinessTiming(outDir)
	if err != nil {
		if s.deps.Logger != nil {
			s.deps.Logger.WithError(err).Warn("capture: readiness timing unavailable")
		}
		return readinessTimelineTiming{}
	}
	if selected == "declared-surface" && timing.outcome == "" && s.deps.Logger != nil {
		s.deps.Logger.Warn("capture: declared readiness outcome unavailable")
	}
	return timing
}

func attachArtifactReferences(executionID string, artifacts []*capturev1.CaptureArtifact) {
	for _, artifact := range artifacts {
		if artifact == nil {
			continue
		}
		kind := strings.ToLower(strings.TrimPrefix(artifact.GetType().String(), "CAPTURE_TYPE_"))
		// A performance capture publishes three separately consumable objects.
		// Bind each reference to the specific measurement in the execution.
		if artifact.GetType() == capturev1.CaptureType_CAPTURE_TYPE_PERFORMANCE {
			switch measurement := artifact.GetMetadata()["artifact"]; measurement {
			case "cdp-trace", "web-vitals", "process-tree":
				kind = measurement
			}
		}
		artifact.Reference = fmt.Sprintf("bas-capture://%s/%s", executionID, kind)
	}
}

func requestedReadinessStrategy(wait *capturev1.WaitFor) string {
	if wait == nil {
		return "generic-navigation"
	}
	switch wait.GetSpec().(type) {
	case *capturev1.WaitFor_Selector:
		return "explicit-selector"
	case *capturev1.WaitFor_TimeoutMs:
		return "explicit-delay"
	case *capturev1.WaitFor_Networkidle:
		return "explicit-networkidle"
	default:
		return "generic-navigation"
	}
}

func captureReadinessDiagnostics(wait *capturev1.WaitFor, selected, outcome string, duration int64, fallback string) *capturev1.CaptureReadinessDiagnostics {
	return captureReadinessDiagnosticsWithResolution(wait, selected, outcome, duration, fallback, ReadinessResolution{})
}

func captureReadinessDiagnosticsWithResolution(wait *capturev1.WaitFor, selected, outcome string, duration int64, fallback string, resolution ReadinessResolution) *capturev1.CaptureReadinessDiagnostics {
	return captureReadinessDiagnosticsWithTiming(wait, selected, outcome, duration, fallback, resolution, readinessTimelineTiming{})
}

func captureReadinessDiagnosticsWithTiming(wait *capturev1.WaitFor, selected, outcome string, duration int64, fallback string, resolution ReadinessResolution, timing readinessTimelineTiming) *capturev1.CaptureReadinessDiagnostics {
	return &capturev1.CaptureReadinessDiagnostics{RequestedStrategy: requestedReadinessStrategy(wait), SelectedStrategy: selected, Outcome: outcome, DurationMs: duration, FallbackReason: fallback, ProfileVersion: resolution.ProfileVersion, Route: resolution.Route, RequiredSurfaceIds: resolution.RequiredSurfaceIDs, NavigationDurationMs: timing.navigationMS, ReadinessWaitDurationMs: timing.readinessWaitMS}
}

func scenarioTarget(raw string) (scenario, route string, ok bool) {
	if !strings.HasPrefix(strings.TrimSpace(raw), "scenario=") {
		return "", "", false
	}
	scenario, route, err := parseScenarioShorthand(raw)
	if err != nil {
		return "", "", false
	}
	return scenario, route, true
}

// appendPostNavigationWait inserts a resolved profile wait after Navigate and
// before any inline DOM or interaction nodes. It is intentionally graph-level
// rather than a NavigateParams timeout so the diagnostic workflow preserves
// the distinction between navigation and functional readiness.
func appendPostNavigationWaits(req *basexecution.ExecuteAdhocRequest, waits []*actionsv1.WaitParams) {
	if req == nil || req.GetFlowDefinition() == nil || len(waits) == 0 {
		return
	}
	flow := req.GetFlowDefinition()
	var navID string
	for _, node := range flow.GetNodes() {
		if node.GetAction().GetNavigate() != nil {
			navID = node.GetId()
			break
		}
	}
	if navID == "" {
		return
	}
	var waitIDs []string
	for _, wait := range waits {
		if wait == nil {
			continue
		}
		waitID := uuid.NewString()
		waitIDs = append(waitIDs, waitID)
		flow.Nodes = append(flow.Nodes, &workflowsv1.WorkflowNodeV2{Id: waitID, Action: &actionsv1.ActionDefinition{Type: actionsv1.ActionType_ACTION_TYPE_WAIT, Params: &actionsv1.ActionDefinition_Wait{Wait: wait}}})
	}
	if len(waitIDs) == 0 {
		return
	}
	var edges []*workflowsv1.WorkflowEdgeV2
	for _, edge := range flow.GetEdges() {
		if edge.GetSource() == navID {
			edges = append(edges, &workflowsv1.WorkflowEdgeV2{Id: edge.GetId(), Source: waitIDs[len(waitIDs)-1], Target: edge.GetTarget()})
			continue
		}
		edges = append(edges, edge)
	}
	edges = append(edges, &workflowsv1.WorkflowEdgeV2{Id: uuid.NewString(), Source: navID, Target: waitIDs[0]})
	for index := 1; index < len(waitIDs); index++ {
		edges = append(edges, &workflowsv1.WorkflowEdgeV2{Id: uuid.NewString(), Source: waitIDs[index-1], Target: waitIDs[index]})
	}
	flow.Edges = edges
}

func appendPostNavigationWait(req *basexecution.ExecuteAdhocRequest, wait *actionsv1.WaitParams) {
	appendPostNavigationWaits(req, []*actionsv1.WaitParams{wait})
}

// resolveURL accepts either a fully-qualified http(s) URL or the
// `scenario=<slug>[,path=<path>]` shorthand documented in §8.2.
func (s *service) resolveURL(ctx context.Context, raw string, interaction bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("url is required"))
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw, nil
	}
	if !strings.HasPrefix(raw, "scenario=") {
		return "", connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("url must be http(s) or scenario=<slug>[,path=<path>] shorthand; got %q", raw))
	}
	slug, path, err := parseScenarioShorthand(raw)
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err)
	}
	if s.deps.Resolver == nil {
		return "", connect.NewError(connect.CodeInvalidArgument,
			errors.New("scenario= shorthand requires a URL resolver; none configured"))
	}
	if interaction {
		slug = localhttp.ScenarioNamespace(slug)
	}
	base := ""
	if resolver, ok := s.deps.Resolver.(uiURLResolver); ok {
		base, err = resolver.ResolveScenarioURL(ctx, slug, "UI_PORT")
	}
	if base == "" || err != nil {
		if interaction {
			return "", connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("interaction target %q has no reachable UI", slug))
		}
		base, err = s.deps.Resolver.ResolveScenarioURLDefault(ctx, slug)
	}
	if err != nil {
		return "", connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("resolve scenario %q: %w", slug, err))
	}
	return strings.TrimRight(base, "/") + path, nil
}

// parseScenarioShorthand splits `scenario=<slug>[,path=<path>]`. Order-
// independent; missing `path=` defaults to `/`.
func parseScenarioShorthand(raw string) (slug, path string, err error) {
	path = "/"
	for _, segment := range strings.Split(raw, ",") {
		kv := strings.SplitN(strings.TrimSpace(segment), "=", 2)
		if len(kv) != 2 {
			return "", "", fmt.Errorf("malformed shorthand segment %q", segment)
		}
		switch kv[0] {
		case "scenario":
			slug = kv[1]
		case "path":
			path = kv[1]
		default:
			return "", "", fmt.Errorf("unknown shorthand key %q", kv[0])
		}
	}
	if !scenarioSlugRE.MatchString(slug) {
		return "", "", fmt.Errorf("scenario slug %q must match %s", slug, scenarioSlugRE)
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return slug, path, nil
}

func normalizeCaptures(in []capturev1.CaptureType) ([]capturev1.CaptureType, error) {
	if len(in) == 0 {
		return []capturev1.CaptureType{capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT}, nil
	}
	for _, c := range in {
		if _, known := capturev1.CaptureType_name[int32(c)]; !known || c == capturev1.CaptureType_CAPTURE_TYPE_UNSPECIFIED {
			return nil, connect.NewError(connect.CodeInvalidArgument,
				fmt.Errorf("capture type %v is not supported", c))
		}
	}
	return in, nil
}

// resolveDimensions applies the preset table from §8.1. Explicit
// width AND height win when both are set. Setting only one is invalid.
func resolveDimensions(d *capturev1.Dimensions) (int32, int32, error) {
	if d == nil {
		preset := viewport.Default()
		return preset.Width, preset.Height, nil
	}
	hasW, hasH := d.Width != nil, d.Height != nil
	if hasW != hasH {
		return 0, 0, connect.NewError(connect.CodeInvalidArgument,
			errors.New("dimensions.width and dimensions.height must be set together"))
	}
	if hasW {
		return d.GetWidth(), d.GetHeight(), nil
	}
	switch d.GetPreset() {
	case capturev1.DimensionsPreset_DIMENSIONS_PRESET_MOBILE:
		preset, err := viewport.Resolve("mobile")
		return preset.Width, preset.Height, err
	case capturev1.DimensionsPreset_DIMENSIONS_PRESET_TABLET:
		preset, err := viewport.Resolve("tablet")
		return preset.Width, preset.Height, err
	case capturev1.DimensionsPreset_DIMENSIONS_PRESET_DESKTOP,
		capturev1.DimensionsPreset_DIMENSIONS_PRESET_UNSPECIFIED:
		preset := viewport.Default()
		return preset.Width, preset.Height, nil
	default:
		return 0, 0, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("unknown dimensions preset: %v", d.GetPreset()))
	}
}

func isDryRun(header string) bool {
	_, ok := truthyValues[strings.ToLower(strings.TrimSpace(header))]
	return ok
}

// buildAdhocRequest constructs the minimal adhoc-workflow payload the
// existing engine accepts: a single navigate node carrying the resolved
// URL, with dimensions surfaced via ExecutionParameters.ViewportWidth/
// Height (engine-native fields, not synthetic env).
//
// When msg.InteractionFlowJson is non-empty it carries a raw
// `bas/flows`-shape JSON (a WorkflowDefinitionV2 protojson body); its
// nodes/edges are spliced after the navigate node so a perf trace spans the
// interaction. Malformed JSON yields a typed error (the handler maps it to
// InvalidArgument). Empty = the default navigate+settle capture.
//
// This translation preserves the interaction graph and adds only the requested
// readiness and final-image actions through the ordinary executor.

func buildAdhocRequest(
	resolvedURL string,
	msg *capturev1.CaptureRequest,
	width, height int32,
	interaction *workflowsv1.WorkflowDefinitionV2,
) (*basexecution.ExecuteAdhocRequest, error) {
	navigateNode := &workflowsv1.WorkflowNodeV2{
		Id: uuid.NewString(),
		Action: &actionsv1.ActionDefinition{
			Type: actionsv1.ActionType_ACTION_TYPE_NAVIGATE,
			Params: &actionsv1.ActionDefinition_Navigate{
				Navigate: navigateParamsFor(resolvedURL, msg.GetWaitFor()),
			},
		},
	}

	nodes := []*workflowsv1.WorkflowNodeV2{navigateNode}
	var edges []*workflowsv1.WorkflowEdgeV2
	// Readiness is deliberately a distinct node. A capture's caller-supplied
	// wait must happen after navigation, not silently become page.goto's
	// deadline. Network-idle remains a NavigateParams wait_until because the
	// driver performs that signal after goto completes.
	predecessorIDs := []string{navigateNode.Id}
	appendNode := func(node *workflowsv1.WorkflowNodeV2) {
		nodes = append(nodes, node)
		for _, predecessorID := range predecessorIDs {
			edges = append(edges, &workflowsv1.WorkflowEdgeV2{Id: uuid.NewString(), Source: predecessorID, Target: node.Id})
		}
		predecessorIDs = []string{node.Id}
	}
	if waitNode := postNavigationWaitNode(msg.GetWaitFor()); waitNode != nil {
		appendNode(waitNode)
	}
	if msg.GetPostReadinessDelayMs() > 0 {
		appendNode(postNavigationWaitNode(&capturev1.WaitFor{Spec: &capturev1.WaitFor_TimeoutMs{TimeoutMs: msg.GetPostReadinessDelayMs()}}))
	}
	if direction := strings.ToLower(strings.TrimSpace(msg.GetDirection())); direction != "" {
		if direction != "ltr" && direction != "rtl" {
			return nil, fmt.Errorf("direction must be ltr or rtl")
		}
		directionNode := &workflowsv1.WorkflowNodeV2{
			Id: uuid.NewString(),
			Action: &actionsv1.ActionDefinition{
				Type: actionsv1.ActionType_ACTION_TYPE_EVALUATE,
				Params: &actionsv1.ActionDefinition_Evaluate{
					Evaluate: &actionsv1.EvaluateParams{Expression: "document.documentElement.dir = " + strconv.Quote(direction) + "; document.body.dir = " + strconv.Quote(direction) + "; true"},
				},
			},
		}
		appendNode(directionNode)
	}

	// Compose the interaction at the compiler's outer boundaries. Its original
	// branch and loop edges decide the path; every outer terminal reaches the
	// requested postlude, independently of declaration order.
	if interaction != nil {
		spliced, err := spliceInteractionFlow(predecessorIDs[0], interaction)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, spliced.nodes...)
		edges = append(edges, spliced.edges...)
		predecessorIDs = spliced.terminals
	}

	appendCapturePostlude(msg, appendNode)

	flowName := "capture"
	flowDesc := "capture @ " + resolvedURL
	flow := &workflowsv1.WorkflowDefinitionV2{
		Metadata: &workflowsv1.WorkflowMetadataV2{
			Name:        &flowName,
			Description: &flowDesc,
		},
		Settings: &workflowsv1.WorkflowSettingsV2{
			ViewportWidth:  &width,
			ViewportHeight: &height,
		},
		Nodes: nodes,
		Edges: edges,
	}
	if metadata := interaction.GetMetadata(); metadata != nil {
		flow.Metadata = proto.Clone(metadata).(*workflowsv1.WorkflowMetadataV2)
		if flow.Metadata.GetName() == "" {
			flow.Metadata.Name = &flowName
		}
	}

	startURL := resolvedURL
	w := width
	h := height
	browserProfile := captureBrowserProfile(msg)
	return &basexecution.ExecuteAdhocRequest{
		FlowDefinition: flow,
		Metadata: &basexecution.ExecutionMetadata{
			Name:        "capture",
			Description: strings.TrimSpace(msg.GetLabel()),
		},
		Parameters: &basexecution.ExecutionParameters{
			StartUrl:       &startURL,
			ViewportWidth:  &w,
			ViewportHeight: &h,
			BrowserProfile: browserProfile,
			ArtifactConfig: &basexecution.ArtifactCollectionConfig{Profile: proto.String(config.ProfileCapture)},
		},
		WaitForCompletion: true,
	}, nil
}

// appendCapturePostlude attaches the final image
// after every interaction terminal, preserving the original graph branching.
func appendCapturePostlude(msg *capturev1.CaptureRequest, appendNode func(*workflowsv1.WorkflowNodeV2)) {
	if captureRequestsScreenshot(msg) {
		selector := strings.TrimSpace(msg.GetScreenshotSelector())
		appendNode(&workflowsv1.WorkflowNodeV2{
			Id: uuid.NewString(),
			Action: &actionsv1.ActionDefinition{
				Type: actionsv1.ActionType_ACTION_TYPE_SCREENSHOT,
				Params: &actionsv1.ActionDefinition_Screenshot{
					Screenshot: &actionsv1.ScreenshotParams{Selector: &selector, FullPage: proto.Bool(false)},
				},
			},
		})
	}
}

func captureRequestsScreenshot(msg *capturev1.CaptureRequest) bool {
	return strings.TrimSpace(msg.GetScreenshotSelector()) != "" || len(msg.GetCaptures()) == 0 ||
		slices.Contains(msg.GetCaptures(), capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT)
}

// captureBrowserProfile applies the per-capture scale override without mutating
// the caller's reusable profile or replacing unrelated fingerprint settings.
func captureBrowserProfile(msg *capturev1.CaptureRequest) *basebase.BrowserProfile {
	profile := msg.GetBrowserProfile()
	dimensions := msg.GetDimensions()
	if dimensions == nil || dimensions.DeviceScaleFactor == nil {
		return profile
	}
	if profile == nil {
		profile = &basebase.BrowserProfile{}
	} else {
		profile = proto.Clone(profile).(*basebase.BrowserProfile)
	}
	if profile.Fingerprint == nil {
		profile.Fingerprint = &basebase.FingerprintSettings{}
	}
	profile.Fingerprint.DeviceScaleFactor = proto.Float64(dimensions.GetDeviceScaleFactor())
	return profile
}

// splicedFlow holds the nodes/edges contributed by an interaction flow,
// already wired to follow the navigate node.
type splicedFlow struct {
	nodes     []*workflowsv1.WorkflowNodeV2
	edges     []*workflowsv1.WorkflowEdgeV2
	terminals []string
}

func parseInteractionFlow(raw string) (*workflowsv1.WorkflowDefinitionV2, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	normalized, err := workflow.NormalizeWorkflowDefinitionV2Bytes([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("interaction_flow_json is not valid JSON: %w", err)
	}
	var def workflowsv1.WorkflowDefinitionV2
	if err := protojson.Unmarshal(normalized, &def); err != nil {
		return nil, fmt.Errorf("interaction_flow_json is not a valid WorkflowDefinitionV2: %w", err)
	}
	return &def, nil
}

// spliceInteractionFlow wires an already normalized interaction flow after
// the supplied predecessor without parsing the same body again.
func spliceInteractionFlow(navigateNodeID string, def *workflowsv1.WorkflowDefinitionV2) (splicedFlow, error) {
	if def == nil {
		return splicedFlow{}, nil
	}
	entry, terminals, err := compiler.WorkflowBoundaries(def)
	if err != nil {
		return splicedFlow{}, fmt.Errorf("interaction_flow_json: %w", err)
	}
	out := splicedFlow{
		nodes:     def.GetNodes(),
		terminals: terminals,
		edges:     append([]*workflowsv1.WorkflowEdgeV2{}, def.GetEdges()...),
	}
	out.edges = append(out.edges, &workflowsv1.WorkflowEdgeV2{
		Id:     uuid.NewString(),
		Source: navigateNodeID,
		Target: entry,
	})
	return out, nil
}

func navigateParamsFor(url string, waitFor *capturev1.WaitFor) *actionsv1.NavigateParams {
	p := &actionsv1.NavigateParams{Url: url}
	if waitFor == nil {
		return p
	}
	switch spec := waitFor.GetSpec().(type) {
	case *capturev1.WaitFor_Networkidle:
		if spec.Networkidle {
			ev := actionsv1.NavigateWaitEvent_NAVIGATE_WAIT_EVENT_NETWORKIDLE
			p.WaitUntil = &ev
		}
	}
	return p
}

// postNavigationWaitNode maps capture-specific selector and duration waits to
// the workflow's first-class Wait action. Keeping this separate from Navigate
// preserves the navigation timeout as a bounded transport operation.
func postNavigationWaitNode(waitFor *capturev1.WaitFor) *workflowsv1.WorkflowNodeV2 {
	if waitFor == nil {
		return nil
	}
	wait := &actionsv1.WaitParams{}
	switch spec := waitFor.GetSpec().(type) {
	case *capturev1.WaitFor_Selector:
		wait.WaitFor = &actionsv1.WaitParams_Selector{Selector: spec.Selector}
	case *capturev1.WaitFor_TimeoutMs:
		wait.WaitFor = &actionsv1.WaitParams_DurationMs{DurationMs: spec.TimeoutMs}
	default:
		return nil
	}
	return &workflowsv1.WorkflowNodeV2{
		Id: uuid.NewString(),
		Action: &actionsv1.ActionDefinition{
			Type:   actionsv1.ActionType_ACTION_TYPE_WAIT,
			Params: &actionsv1.ActionDefinition_Wait{Wait: wait},
		},
	}
}

// synthesizeArtifacts produces one CaptureArtifact per requested type
// with a deterministic placeholder path. Used only for dry-run, where
// the executor is intentionally not called and there is no real bundle
// on disk; callers can still exercise their response-handling code.
func synthesizeArtifacts(outDir string, captures []capturev1.CaptureType) []*capturev1.CaptureArtifact {
	out := make([]*capturev1.CaptureArtifact, 0, len(captures))
	for _, c := range captures {
		out = append(out, &capturev1.CaptureArtifact{
			Type: c,
			Path: filepath.Join(outDir, canonicalFileName(c)),
		})
	}
	return out
}

// artifactFromFile builds an artifact for a single named export file,
// degrading to an unavailable artifact when the file is absent. Shared
// with producer.go's fileProducer.
func artifactFromFile(c capturev1.CaptureType, path string) *capturev1.CaptureArtifact {
	info, err := os.Stat(path)
	if err != nil {
		return unavailableArtifact(c, path)
	}
	return &capturev1.CaptureArtifact{
		Type:      c,
		Path:      path,
		SizeBytes: info.Size(),
		Metadata:  map[string]string{"filename": filepath.Base(path)},
	}
}

// unavailableArtifact builds the placeholder artifact returned for a
// capture type the executor's folder export cannot produce. The reason
// is sourced from the captureTypeMetadata table so it stays in lockstep
// with availability.
func unavailableArtifact(c capturev1.CaptureType, path string) *capturev1.CaptureArtifact {
	reason := metaFor(c).availableReason
	if reason == "" {
		reason = unavailableExportReason
	}
	return unavailableArtifactWithReason(c, path, reason)
}

// perfTraceMissingReason is the accurate reason a performance capture that
// otherwise executed has no trace file: the browser session ran but did not
// finalize performance.json — a capture failure that is often a transient
// casualty of concurrent capture load and clears on retry. It is deliberately
// NOT the generic export reason, and deliberately does NOT assert "no browser":
// a genuinely browser-less environment fails session start (surfaced as an RPC
// error upstream), not as a completed-but-traceless run.
const perfTraceMissingReason = "the browser session did not finalize a performance trace this run (capture failed — often transient under concurrent capture load; retry)"

// unavailableArtifactWithReason builds an unavailable artifact carrying an
// explicit reason in metadata, so the omission is surfaced honestly rather
// than silently or with a misleading default.
func unavailableArtifactWithReason(c capturev1.CaptureType, path, reason string) *capturev1.CaptureArtifact {
	return &capturev1.CaptureArtifact{
		Type: c,
		Path: path,
		Metadata: map[string]string{
			"unavailable": "true",
			"reason":      reason,
		},
	}
}
