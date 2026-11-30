package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/storage"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	"workspace-sandbox/internal/driver"
	"workspace-sandbox/internal/replayseal"
	"workspace-sandbox/internal/replaytest"
	"workspace-sandbox/internal/types"
)

func (h *ConnectHandler) StartReplayTest(ctx context.Context, req *connect.Request[workspacev1.StartReplayTestRequest]) (*connect.Response[workspacev1.StartReplayTestResponse], error) {
	owner, err := h.replayTestService()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("replay test owner is unavailable"))
	}
	request := replaytest.Request{
		OperationIdempotencyKey: req.Msg.GetOperationIdempotencyKey(), CaseID: req.Msg.GetCaseId(), Role: protoReplayRole(req.Msg.GetRole()),
		SealDigest: req.Msg.GetSealDigest(), EvaluatorBundleID: req.Msg.GetEvaluatorBundleId(), EvaluatorBundleDigest: req.Msg.GetEvaluatorBundleDigest(),
		EntryPoint: req.Msg.GetEntryPoint(), TimeoutSeconds: req.Msg.GetTimeoutSeconds(),
	}
	for _, file := range req.Msg.GetFiles() {
		if file != nil {
			request.Files = append(request.Files, replaytest.File{RelativePath: file.GetRelativePath(), Content: append([]byte(nil), file.GetContent()...), SHA256: file.GetSha256()})
		}
	}
	operation, replayed, err := owner.Start(ctx, request)
	if err != nil {
		if errors.Is(err, replaytest.ErrConflict) {
			return nil, connect.NewError(connect.CodeAlreadyExists, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	response := replayTestStartResponse(operation)
	response.Success = true
	if replayed {
		response.Success = true
	}
	return connect.NewResponse(response), nil
}

func (h *ConnectHandler) WaitReplayTest(ctx context.Context, req *connect.Request[workspacev1.WaitReplayTestRequest]) (*connect.Response[workspacev1.WaitReplayTestResponse], error) {
	owner, err := h.replayTestService()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("replay test owner is unavailable"))
	}
	wait := time.Duration(req.Msg.GetWaitSeconds()) * time.Second
	operation, err := owner.Wait(ctx, req.Msg.GetOperationId(), req.Msg.GetCaseId(), req.Msg.GetSealDigest(), wait)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, connect.NewError(connect.CodeCanceled, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, connect.NewError(connect.CodeDeadlineExceeded, err)
		}
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(replayTestWaitResponse(operation)), nil
}

func (h *ConnectHandler) replayTestService() (*replaytest.Owner, error) {
	h.replayTestOnce.Do(func() {
		if h.processHandlers == nil {
			h.replayTestErr = errors.New("process containment handler was not wired")
			return
		}
		resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
		if err != nil {
			h.replayTestErr = err
			return
		}
		scenarioID, err := storage.ScenarioNamespace("workspace-sandbox")
		if err != nil {
			h.replayTestErr = err
			return
		}
		root, err := resolver.Path(storage.Options{ScenarioID: scenarioID}, storage.ClassData, "replay-tests")
		if err != nil {
			h.replayTestErr = err
			return
		}
		h.replayTestRoot = root
		h.replayTestOwner, h.replayTestErr = replaytest.NewOwner(root, h.executeReplayTest, h.verifyReplayTestSeal)
		if h.replayTestErr == nil {
			h.replayTestErr = h.cleanupInterruptedReplaySandboxes()
		}
	})
	return h.replayTestOwner, h.replayTestErr
}

func (h *ConnectHandler) verifyReplayTestSeal(ctx context.Context, req replaytest.Request) error {
	owner, err := h.replaySealOwner()
	if err != nil {
		return err
	}
	return owner.Verify(req.CaseID, req.Role, req.SealDigest)
}

func (h *ConnectHandler) cleanupInterruptedReplaySandboxes() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	listed, err := h.Service.List(ctx, &types.ListFilter{Tags: []string{"f9-bounty-replay"}, Limit: 10000})
	if err != nil {
		return fmt.Errorf("list interrupted replay sandboxes: %w", err)
	}
	for _, sb := range listed.Sandboxes {
		if sb == nil || !strings.HasPrefix(sb.Owner, "f9-bounty-replay/") {
			continue
		}
		if err := h.Service.Delete(ctx, sb.ID); err != nil {
			return fmt.Errorf("remove interrupted replay sandbox %s: %w", sb.ID, err)
		}
	}
	return nil
}

func (h *ConnectHandler) executeReplayTest(ctx context.Context, operationID string, req replaytest.Request) (replaytest.Result, error) {
	var result replaytest.Result
	sealOwner, err := h.replaySealOwner()
	if err != nil {
		return result, err
	}
	candidateRoot, err := sealOwner.Resolve(req.CaseID, req.Role, req.SealDigest)
	if err != nil {
		return result, err
	}
	if err := sealOwner.Verify(req.CaseID, req.Role, req.SealDigest); err != nil {
		return result, err
	}
	result.SealIntactBefore = true
	toolchain, err := replaytest.ResolveToolchain(h.processHandlers.Config.Driver.ProjectRoot, filepath.Join(h.replayTestRoot, "toolchain"))
	if err != nil {
		return result, fmt.Errorf("frozen evaluator toolchain is unavailable: %w", err)
	}
	noLock := true
	sandbox, err := h.Service.Create(ctx, &types.CreateRequest{Name: "F9 frozen replay " + req.CaseID, ProjectRoot: candidateRoot, ScopePath: candidateRoot, AuxiliaryRoots: []string{toolchain.AuxiliaryRoot}, Owner: "f9-bounty-replay/" + operationID, OwnerType: types.OwnerTypeSystem, Tags: []string{"f9-bounty-replay", "f9-bounty-replay-" + string(req.Role)}, NoLock: &noLock, IdempotencyKey: "f9-bounty-replay-" + operationID})
	if err != nil {
		return result, fmt.Errorf("create isolated replay sandbox: %w", err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = h.Service.Delete(cleanupCtx, sandbox.ID)
	}()
	workspaceRoot, err := h.Service.GetWorkspacePath(ctx, sandbox.ID)
	if err != nil {
		return result, fmt.Errorf("resolve replay workspace: %w", err)
	}
	evaluatorDir := filepath.Join(workspaceRoot, ".vrooli-replay-evaluator-"+operationID)
	if err := os.Mkdir(evaluatorDir, 0o700); err != nil {
		return result, fmt.Errorf("create isolated evaluator directory: %w", err)
	}
	toolDir := filepath.Join(workspaceRoot, ".vrooli-replay-tools-"+operationID)
	if err := os.Mkdir(toolDir, 0o700); err != nil {
		return result, fmt.Errorf("create owner replay runtime directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(toolDir, "runtime.cjs"), replaytest.RuntimeHarness(), 0o400); err != nil {
		return result, fmt.Errorf("write owner replay runtime: %w", err)
	}
	for _, file := range req.Files {
		path := filepath.Join(evaluatorDir, filepath.FromSlash(file.RelativePath))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return result, fmt.Errorf("create evaluator path: %w", err)
		}
		if err := os.WriteFile(path, file.Content, 0o400); err != nil {
			return result, fmt.Errorf("write evaluator file: %w", err)
		}
	}
	insideEntry := filepath.ToSlash(filepath.Join(filepath.Base(evaluatorDir), filepath.FromSlash(req.EntryPoint)))
	command, args, env, policyFiles, err := replayEvaluatorCommand(toolchain, req.EntryPoint, insideEntry, filepath.Base(toolDir))
	if err != nil {
		return result, err
	}
	requestBody, err := json.Marshal(ExecRequest{Command: command, Args: args, Env: env, PolicyFiles: policyFiles, WorkingDir: driver.NamespaceWorkspacePath, IsolationLevel: "full", ExecutionMode: "protected", AllowNetwork: boolPointer(false), DisableHostHome: true, TimeoutSec: int(req.TimeoutSeconds), MemoryLimitMB: 2048, CPUTimeSec: int(req.TimeoutSeconds), MaxProcesses: 32, MaxOpenFiles: 256})
	if err != nil {
		return result, err
	}
	httpReq := httptest.NewRequest(http.MethodPost, "/sandboxes/"+sandbox.ID.String()+"/exec", bytes.NewReader(requestBody)).WithContext(ctx)
	httpReq = mux.SetURLVars(httpReq, map[string]string{"id": sandbox.ID.String()})
	writer := httptest.NewRecorder()
	h.processHandlers.Exec(writer, httpReq)
	if writer.Code != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(writer.Body.Bytes(), &failure)
		detail := strings.TrimSpace(failure.Error)
		if detail == "" {
			detail = strings.TrimSpace(writer.Body.String())
		}
		if detail == "" {
			return result, fmt.Errorf("isolated evaluator launch failed with status %d", writer.Code)
		}
		return result, fmt.Errorf("isolated evaluator launch failed with status %d: %s", writer.Code, replaytestBoundedDetail(detail, ""))
	}
	var execution struct {
		ExitCode    int                       `json:"exitCode"`
		Stdout      string                    `json:"stdout"`
		Stderr      string                    `json:"stderr"`
		TimedOut    bool                      `json:"timedOut"`
		Containment *types.SandboxContainment `json:"containment"`
	}
	if err := json.Unmarshal(writer.Body.Bytes(), &execution); err != nil {
		return result, fmt.Errorf("decode isolated evaluator result: %w", err)
	}
	resultPayload, _ := json.Marshal(struct {
		ExitCode              int             `json:"exitCode"`
		Stdout                string          `json:"stdout"`
		Stderr                string          `json:"stderr"`
		TimedOut              bool            `json:"timedOut"`
		CaseID                string          `json:"caseId"`
		Role                  replayseal.Role `json:"role"`
		SealDigest            string          `json:"sealDigest"`
		EvaluatorBundleDigest string          `json:"evaluatorBundleDigest"`
		EntryPoint            string          `json:"entryPoint"`
		ToolchainDigest       string          `json:"toolchainDigest"`
	}{execution.ExitCode, execution.Stdout, execution.Stderr, execution.TimedOut, req.CaseID, req.Role, req.SealDigest, req.EvaluatorBundleDigest, req.EntryPoint, toolchain.Fingerprint()})
	resultHash := sha256.Sum256(resultPayload)
	result.ResultDigest = hex.EncodeToString(resultHash[:])
	result.Detail = replaytestBoundedDetail(execution.Stdout, execution.Stderr)
	result.Outcome = classifyReplayExecution(execution.ExitCode, execution.TimedOut, execution.Stdout, execution.Stderr)
	if execution.TimedOut {
		result.Detail = "frozen evaluator exceeded its wall-time limit"
	}
	if execution.Containment == nil || execution.Containment.Mode != "protected" || !containsString(execution.Containment.Enforcements, driver.EnforcementNetworkDeny) {
		result.Outcome = replaytest.InfrastructureFailed
		result.Detail = "host could not prove network-denied protected execution"
	}
	if err := sealOwner.Verify(req.CaseID, req.Role, req.SealDigest); err != nil {
		result.Outcome = replaytest.InfrastructureFailed
		result.SealIntactAfter = false
		result.Detail = "sealed input changed during evaluator execution"
	} else {
		result.SealIntactAfter = true
	}
	return result, nil
}

func replayEvaluatorCommand(toolchain replaytest.Toolchain, entrypoint, insideEntry, toolDirName string) (string, []string, map[string]string, []types.PolicyFile, error) {
	entryPath := filepath.ToSlash(filepath.Join(driver.NamespaceWorkspacePath, insideEntry))
	apiTarget := "/opt/f9-replay-toolchain/esbuild-main.js"
	binaryTarget := "/opt/f9-replay-toolchain/esbuild"
	switch strings.ToLower(filepath.Ext(entrypoint)) {
	case ".cjs", ".js", ".ts":
		if toolchain.EsbuildAPI == "" || toolchain.EsbuildBinary == "" || toolchain.EsbuildAPIHash == "" || toolchain.EsbuildBinaryHash == "" {
			return "", nil, nil, nil, fmt.Errorf("pinned JavaScript evaluator toolchain is unavailable")
		}
		return "node", []string{entryPath}, map[string]string{
			"REPLAY_KIT": filepath.ToSlash(filepath.Join(driver.NamespaceWorkspacePath, toolDirName)), "REPLAY_SOURCE": driver.NamespaceWorkspacePath,
			"F9_REPLAY_ESBUILD_API": apiTarget, "ESBUILD_BINARY_PATH": binaryTarget,
		}, []types.PolicyFile{{Source: toolchain.EsbuildAPI, Target: apiTarget, SHA256: toolchain.EsbuildAPIHash}, {Source: toolchain.EsbuildBinary, Target: binaryTarget, SHA256: toolchain.EsbuildBinaryHash}}, nil
	case ".py":
		if toolchain.PythonBinary == "" || toolchain.PythonBinaryHash == "" {
			return "", nil, nil, nil, fmt.Errorf("frozen Python evaluator interpreter is unavailable")
		}
		pythonTarget := "/opt/f9-replay-toolchain/python3"
		return pythonTarget, []string{entryPath, driver.NamespaceWorkspacePath}, map[string]string{"PYTHONDONTWRITEBYTECODE": "1", "PYTHONNOUSERSITE": "1"}, []types.PolicyFile{{Source: toolchain.PythonBinary, Target: pythonTarget, SHA256: toolchain.PythonBinaryHash}}, nil
	default:
		return "", nil, nil, nil, fmt.Errorf("unsupported frozen evaluator entrypoint extension %q", filepath.Ext(entrypoint))
	}
}

func classifyReplayExecution(exitCode int, timedOut bool, stdout, stderr string) replaytest.Outcome {
	if timedOut {
		return replaytest.InfrastructureFailed
	}
	// A valid harness run emits a complete machine-readable marker. Missing or
	// inconsistent evidence (including a syntax/loader failure before the test
	// harness ran) cannot pass or masquerade as expected red.
	output := stdout + "\n" + stderr
	marker := strings.LastIndex(output, "BOUNTY_RESULT:")
	if marker < 0 {
		return classifyPythonReplayExecution(exitCode, output)
	}
	line := strings.TrimSpace(strings.SplitN(output[marker+len("BOUNTY_RESULT:"):], "\n", 2)[0])
	var summary struct {
		Total  int `json:"total"`
		Passed int `json:"passed"`
		Failed int `json:"failed"`
		Tests  []struct {
			Status    string `json:"status"`
			ErrorName string `json:"errorName"`
		} `json:"tests"`
	}
	if err := json.Unmarshal([]byte(line), &summary); err != nil || summary.Total <= 0 || len(summary.Tests) != summary.Total || summary.Passed+summary.Failed != summary.Total {
		return replaytest.InfrastructureFailed
	}
	if exitCode == 0 && summary.Failed == 0 {
		return replaytest.Passed
	}
	if exitCode == 0 || summary.Failed == 0 {
		return replaytest.InfrastructureFailed
	}
	for _, test := range summary.Tests {
		if test.Status == "fail" && test.ErrorName != "AssertionError" {
			return replaytest.InfrastructureFailed
		}
	}
	return replaytest.AssertionFailed
}

var pythonResultLine = regexp.MustCompile(`(?m)^RESULT ([0-9]+)/([0-9]+) qualification assertions passed$`)

// Python frozen evaluators use the already-retained `RESULT n/m qualification
// assertions passed` summary. They remain assertion-only evidence: interpreter
// failures or incomplete summaries cannot be mistaken for expected red.
func classifyPythonReplayExecution(exitCode int, output string) replaytest.Outcome {
	matches := pythonResultLine.FindAllStringSubmatch(output, -1)
	if len(matches) != 1 {
		return replaytest.InfrastructureFailed
	}
	passed, passErr := strconv.Atoi(matches[0][1])
	total, totalErr := strconv.Atoi(matches[0][2])
	if passErr != nil || totalErr != nil || total <= 0 || passed < 0 || passed > total {
		return replaytest.InfrastructureFailed
	}
	if exitCode == 0 && passed == total {
		return replaytest.Passed
	}
	if exitCode != 0 && passed < total {
		return replaytest.AssertionFailed
	}
	return replaytest.InfrastructureFailed
}

func boolPointer(v bool) *bool { return &v }
func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
func replaytestBoundedDetail(stdout, stderr string) string {
	value := strings.TrimSpace(stdout + "\n" + stderr)
	if len(value) > replaytest.MaxDetailBytes {
		return value[:replaytest.MaxDetailBytes] + "…"
	}
	return value
}

func protoReplayRole(role workspacev1.ReplaySealRole) replayseal.Role {
	switch role {
	case workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_SOURCE:
		return replayseal.RoleSource
	case workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_CANDIDATE:
		return replayseal.RoleCandidate
	case workspacev1.ReplaySealRole_REPLAY_SEAL_ROLE_REFERENCE:
		return replayseal.RoleReference
	default:
		return ""
	}
}
func wireReplayTestOutcome(outcome replaytest.Outcome) workspacev1.ReplayTestOutcome {
	switch outcome {
	case replaytest.Running:
		return workspacev1.ReplayTestOutcome_REPLAY_TEST_OUTCOME_RUNNING
	case replaytest.Passed:
		return workspacev1.ReplayTestOutcome_REPLAY_TEST_OUTCOME_PASSED
	case replaytest.AssertionFailed:
		return workspacev1.ReplayTestOutcome_REPLAY_TEST_OUTCOME_ASSERTION_FAILED
	case replaytest.InfrastructureFailed:
		return workspacev1.ReplayTestOutcome_REPLAY_TEST_OUTCOME_INFRASTRUCTURE_FAILED
	case replaytest.Interrupted:
		return workspacev1.ReplayTestOutcome_REPLAY_TEST_OUTCOME_INTERRUPTED
	default:
		return workspacev1.ReplayTestOutcome_REPLAY_TEST_OUTCOME_UNSPECIFIED
	}
}
func replayTestStartResponse(op replaytest.Operation) *workspacev1.StartReplayTestResponse {
	return &workspacev1.StartReplayTestResponse{OperationId: op.ID, CaseId: op.Request.CaseID, Role: wireReplayRole(op.Request.Role), SealDigest: op.Request.SealDigest, EvaluatorBundleId: op.Request.EvaluatorBundleID, EvaluatorBundleDigest: op.Request.EvaluatorBundleDigest, EntryPoint: op.Request.EntryPoint, Outcome: wireReplayTestOutcome(op.Outcome), ResultDigest: op.ResultDigest, SealIntactBefore: op.SealIntactBefore, SealIntactAfter: op.SealIntactAfter, Detail: op.Detail}
}
func replayTestWaitResponse(op replaytest.Operation) *workspacev1.WaitReplayTestResponse {
	return &workspacev1.WaitReplayTestResponse{Success: true, OperationId: op.ID, CaseId: op.Request.CaseID, Role: wireReplayRole(op.Request.Role), SealDigest: op.Request.SealDigest, EvaluatorBundleId: op.Request.EvaluatorBundleID, EvaluatorBundleDigest: op.Request.EvaluatorBundleDigest, EntryPoint: op.Request.EntryPoint, Outcome: wireReplayTestOutcome(op.Outcome), ResultDigest: op.ResultDigest, SealIntactBefore: op.SealIntactBefore, SealIntactAfter: op.SealIntactAfter, Detail: op.Detail}
}
