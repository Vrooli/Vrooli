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
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/storage"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	"workspace-sandbox/internal/driver"
	"workspace-sandbox/internal/replayseal"
	"workspace-sandbox/internal/repositorytest"
	"workspace-sandbox/internal/types"
)

func (h *ConnectHandler) StartRepositoryTest(ctx context.Context, req *connect.Request[workspacev1.StartRepositoryTestRequest]) (*connect.Response[workspacev1.StartRepositoryTestResponse], error) {
	owner, err := h.repositoryTestService()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("repository test owner is unavailable"))
	}
	msg := req.Msg
	request := repositorytest.Request{OperationIdempotencyKey: msg.GetOperationIdempotencyKey(), CaseID: msg.GetCaseId(), SealDigest: msg.GetSealDigest(), BaseTreeDigest: msg.GetBaseTreeDigest(), SuiteID: msg.GetSuiteId(), SuiteDigest: msg.GetSuiteDigest(), TimeoutSeconds: msg.GetTimeoutSeconds()}
	op, _, err := owner.Start(ctx, request)
	if err != nil {
		if errors.Is(err, repositorytest.ErrConflict) {
			return nil, connect.NewError(connect.CodeAlreadyExists, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(repoTestStartResponse(op)), nil
}

func (h *ConnectHandler) WaitRepositoryTest(ctx context.Context, req *connect.Request[workspacev1.WaitRepositoryTestRequest]) (*connect.Response[workspacev1.WaitRepositoryTestResponse], error) {
	owner, err := h.repositoryTestService()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("repository test owner is unavailable"))
	}
	msg := req.Msg
	op, err := owner.Wait(ctx, msg.GetOperationId(), msg.GetCaseId(), msg.GetBaseTreeDigest(), msg.GetSuiteDigest(), time.Duration(msg.GetWaitSeconds())*time.Second)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, connect.NewError(connect.CodeCanceled, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, connect.NewError(connect.CodeDeadlineExceeded, err)
		}
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(repoTestWaitResponse(op)), nil
}

func (h *ConnectHandler) repositoryTestService() (*repositorytest.Owner, error) {
	h.repositoryTestOnce.Do(func() {
		if h.processHandlers == nil {
			h.repositoryTestErr = errors.New("process containment handler was not wired")
			return
		}
		resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
		if err != nil {
			h.repositoryTestErr = err
			return
		}
		scenarioID, err := storage.ScenarioNamespace("workspace-sandbox")
		if err != nil {
			h.repositoryTestErr = err
			return
		}
		root, err := resolver.Path(storage.Options{ScenarioID: scenarioID}, storage.ClassData, "repository-tests")
		if err != nil {
			h.repositoryTestErr = err
			return
		}
		h.repositoryTestRoot = root
		h.repositoryTestOwner, h.repositoryTestErr = repositorytest.NewOwner(root, h.executeRepositoryTest, h.verifyRepositoryTestSeal)
		if h.repositoryTestErr == nil {
			h.repositoryTestErr = h.cleanupInterruptedRepositorySandboxes(h.repositoryTestOwner)
		}
	})
	return h.repositoryTestOwner, h.repositoryTestErr
}

func (h *ConnectHandler) cleanupInterruptedRepositorySandboxes(owner *repositorytest.Owner) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	listed, err := h.Service.List(ctx, &types.ListFilter{Tags: []string{"lm22-repository-test"}, Limit: 10000})
	if err != nil {
		return fmt.Errorf("list interrupted objective test sandboxes: %w", err)
	}
	interrupted := owner.InterruptedOperationIDs()
	wanted := make(map[string]struct{}, len(interrupted))
	for _, id := range interrupted {
		wanted[id] = struct{}{}
	}
	for _, sb := range interruptedSandboxes(listed.Sandboxes, interrupted) {
		if sb == nil || !strings.HasPrefix(sb.Owner, "lm22-repository-test/") {
			continue
		}
		opID := strings.TrimPrefix(sb.Owner, "lm22-repository-test/")
		if _, ok := wanted[opID]; !ok {
			continue
		}
		if err := h.Service.Delete(ctx, sb.ID); err != nil {
			return fmt.Errorf("remove interrupted objective test sandbox %s: %w", sb.ID, err)
		}
	}
	for _, id := range owner.InterruptedOperationIDs() {
		if err := owner.MarkInterruptedCleanupComplete(id); err != nil {
			return fmt.Errorf("record interrupted objective test cleanup %s: %w", id, err)
		}
	}
	return nil
}

func interruptedSandboxes(sandboxes []*types.Sandbox, operationIDs []string) []*types.Sandbox {
	wanted := make(map[string]struct{}, len(operationIDs))
	for _, id := range operationIDs {
		wanted[id] = struct{}{}
	}
	var selected []*types.Sandbox
	for _, sb := range sandboxes {
		if sb == nil || !strings.HasPrefix(sb.Owner, "lm22-repository-test/") {
			continue
		}
		if _, ok := wanted[strings.TrimPrefix(sb.Owner, "lm22-repository-test/")]; ok {
			selected = append(selected, sb)
		}
	}
	return selected
}

func (h *ConnectHandler) verifyRepositoryTestSeal(ctx context.Context, req repositorytest.Request) error {
	owner, err := h.replaySealOwner()
	if err != nil {
		return err
	}
	return owner.Verify(req.CaseID, replayseal.RoleSource, req.SealDigest)
}

func (h *ConnectHandler) executeRepositoryTest(ctx context.Context, operationID string, req repositorytest.Request, suite repositorytest.Descriptor) (result repositorytest.Result, runErr error) {
	result = repositorytest.Result{Outcome: repositorytest.InfrastructureFailed}
	sealOwner, err := h.replaySealOwner()
	if err != nil {
		return result, err
	}
	if err := sealOwner.Verify(req.CaseID, replayseal.RoleSource, req.SealDigest); err != nil {
		return result, err
	}
	result.SourceIntactBefore = true
	baseRoot, err := sealOwner.Resolve(req.CaseID, replayseal.RoleSource, req.SealDigest)
	if err != nil {
		return result, err
	}
	noLock := true
	sandbox, err := h.Service.Create(ctx, &types.CreateRequest{Name: "Objective repository test " + req.CaseID, ProjectRoot: baseRoot, ScopePath: baseRoot, Owner: "lm22-repository-test/" + operationID, OwnerType: types.OwnerTypeSystem, Tags: []string{"lm22-repository-test"}, NoLock: &noLock, IdempotencyKey: "lm22-repository-test-" + operationID, Behavior: types.SandboxBehavior{EphemeralPaths: append([]string(nil), objectiveSuiteScratchPaths...)}})
	if err != nil {
		return result, fmt.Errorf("create isolated objective test sandbox: %w", err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if deleteErr := h.Service.Delete(cleanupCtx, sandbox.ID); deleteErr != nil {
			result.Outcome = repositorytest.InfrastructureFailed
			result.CleanupComplete = false
			result.Detail = "sandbox teardown failed: " + deleteErr.Error()
			return
		}
		if cleanupErr := verifyObjectiveSandboxPathsRemoved(sandbox); cleanupErr != nil {
			result.Outcome = repositorytest.InfrastructureFailed
			result.CleanupComplete = false
			result.Detail = "sandbox teardown could not be verified: " + cleanupErr.Error()
			return
		}
		result.CleanupComplete = true
		result.CleanupDigest = digestText("deleted\x00" + sandbox.ID.String() + "\x00" + req.BaseTreeDigest + "\x00" + req.SuiteDigest)
	}()
	workspaceRoot, err := h.Service.GetWorkspacePath(ctx, sandbox.ID)
	if err != nil {
		return result, fmt.Errorf("resolve isolated objective test workspace: %w", err)
	}
	if err := prepareObjectiveScratch(workspaceRoot, objectiveSuiteScratchPaths); err != nil {
		return result, err
	}
	requestBody, err := json.Marshal(objectiveSuiteExecRequest(suite, req))
	if err != nil {
		return result, err
	}
	httpReq := httptest.NewRequest(http.MethodPost, "/sandboxes/"+sandbox.ID.String()+"/exec", bytes.NewReader(requestBody)).WithContext(ctx)
	httpReq = mux.SetURLVars(httpReq, map[string]string{"id": sandbox.ID.String()})
	writer := httptest.NewRecorder()
	h.processHandlers.Exec(writer, httpReq)
	if writer.Code != http.StatusOK {
		return result, fmt.Errorf("objective repository suite launch failed with status %d", writer.Code)
	}
	var execution ExecResponse
	if err := json.Unmarshal(writer.Body.Bytes(), &execution); err != nil {
		return result, fmt.Errorf("decode objective suite result: %w", err)
	}
	result.ResultDigest = digestText(req.BaseTreeDigest + "\x00" + req.SuiteDigest + "\x00" + fmt.Sprint(execution.ExitCode) + "\x00" + execution.Stdout + "\x00" + execution.Stderr)
	result.Detail = repositoryTestSummary(execution.Stdout, execution.Stderr, execution.ExitCode)
	if execution.TimedOut {
		result.Outcome = repositorytest.InfrastructureFailed
		result.Detail = "objective repository suite timed out"
	} else {
		result.Outcome = classifyRepositoryTest(execution.ExitCode, execution.Stdout)
	}
	if execution.Containment == nil || execution.Containment.Mode != "protected" || !containsString(execution.Containment.Enforcements, driver.EnforcementNetworkDeny) {
		result.Outcome = repositorytest.InfrastructureFailed
		result.Detail = "host could not prove network-denied protected execution"
	}
	if verifyErr := sealOwner.Verify(req.CaseID, replayseal.RoleSource, req.SealDigest); verifyErr != nil {
		result.Outcome = repositorytest.InfrastructureFailed
		result.SourceIntactAfter = false
		result.Detail = "sealed source tree changed during objective test execution"
	} else {
		result.SourceIntactAfter = true
	}
	return result, nil
}

// objectiveSuiteScratchPaths are the pinned Go suite's cache and temp roots.
// They are declared ephemeral on the sandbox so diff/approval capture omits
// them and teardown disposes only these exact paths before snapshotting.
var objectiveSuiteScratchPaths = []string{".vrooli-test-cache", ".vrooli-test-tmp"}

// prepareObjectiveScratch creates each scratch directory directly under the
// sandbox workspace root without following symlinks and refuses to reuse a
// pre-existing source path. This keeps sealed source content and any owner
// files outside the disposable lifecycle.
func prepareObjectiveScratch(workspaceRoot string, paths []string) error {
	root, err := os.OpenRoot(workspaceRoot)
	if err != nil {
		return fmt.Errorf("open isolated objective test workspace: %w", err)
	}
	defer root.Close()
	for _, path := range paths {
		if err := root.Mkdir(path, 0o700); err != nil {
			if errors.Is(err, os.ErrExist) {
				return fmt.Errorf("isolated objective test scratch path already exists: %s", path)
			}
			return fmt.Errorf("create isolated test scratch directory: %w", err)
		}
	}
	return nil
}

func verifyObjectiveSandboxPathsRemoved(sandbox *types.Sandbox) error {
	if sandbox == nil {
		return errors.New("sandbox identity is unavailable")
	}
	for _, path := range []string{sandbox.MergedDir, sandbox.UpperDir, sandbox.WorkDir, sandbox.HomeUpperDir, sandbox.HomeWorkDir, sandbox.HomeMergedDir} {
		if strings.TrimSpace(path) == "" {
			continue
		}
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("owned sandbox path remains: %s", filepath.Base(path))
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("inspect owned sandbox path %s: %w", filepath.Base(path), err)
		}
	}
	return nil
}

type goTestEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
}

func classifyRepositoryTest(exitCode int, output string) repositorytest.Outcome {
	var tests, failures, packageFailures int
	for _, line := range strings.Split(output, "\n") {
		var event goTestEvent
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		if event.Test != "" && (event.Action == "pass" || event.Action == "fail" || event.Action == "skip") {
			tests++
			if event.Action == "fail" {
				failures++
			}
		} else if event.Test == "" && event.Action == "fail" {
			packageFailures++
		}
	}
	if tests == 0 && packageFailures == 0 {
		return repositorytest.InfrastructureFailed
	}
	if (failures > 0 || packageFailures > 0) && exitCode != 0 {
		return repositorytest.Failed
	}
	if failures == 0 && exitCode == 0 {
		return repositorytest.Passed
	}
	return repositorytest.InfrastructureFailed
}

// The pinned Go suite keeps the executor's hard process budget. Go's default
// build parallelism follows runtime.NumCPU(); under host contention that let
// go test spawn enough compile/vet/link tasks to exceed RLIMIT_NPROC=128 and
// fail fork/exec with EAGAIN. Apply the launch-policy concurrency bound here
// at the protected executor so the pinned suite descriptor and its digest
// remain unchanged for cross-scenario consumers.
const (
	objectiveSuiteMaxProcesses = 128
	objectiveSuiteGoMaxProcs   = "2"
)

// objectiveSuiteExecRequest is the exact protected launch request for the
// pinned objective suite. Process limits stay hard-bounded, while internal
// Go tool concurrency is bounded to fit the same budget.
func objectiveSuiteExecRequest(suite repositorytest.Descriptor, req repositorytest.Request) ExecRequest {
	env := suiteEnv(suite.Env)
	env["GOMAXPROCS"] = objectiveSuiteGoMaxProcs
	return ExecRequest{
		Command:         suite.Command,
		Args:            append([]string(nil), suite.Args...),
		Env:             env,
		WorkingDir:      driver.NamespaceWorkspacePath,
		IsolationLevel:  "full",
		ExecutionMode:   "protected",
		AllowNetwork:    boolPointer(false),
		DisableHostHome: true,
		TimeoutSec:      int(req.TimeoutSeconds),
		MemoryLimitMB:   4096,
		CPUTimeSec:      int(req.TimeoutSeconds),
		MaxProcesses:    objectiveSuiteMaxProcesses,
		MaxOpenFiles:    1024,
	}
}

func suiteEnv(values []string) map[string]string {
	out := make(map[string]string, len(values))
	for _, item := range values {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) == 2 {
			out[parts[0]] = parts[1]
		}
	}
	return out
}
func repositoryTestSummary(stdout, stderr string, exitCode int) string {
	var packages, tests, passed, failed, skipped int
	seenPackages := make(map[string]struct{})
	for _, line := range strings.Split(stdout, "\n") {
		var event goTestEvent
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		if event.Package != "" {
			seenPackages[event.Package] = struct{}{}
		}
		if event.Test == "" {
			continue
		}
		switch event.Action {
		case "pass":
			tests++
			passed++
		case "fail":
			tests++
			failed++
		case "skip":
			tests++
			skipped++
		}
	}
	packages = len(seenPackages)
	code := "suite_passed"
	if exitCode != 0 {
		code = "suite_failed"
	}
	if strings.TrimSpace(stdout) == "" && strings.TrimSpace(stderr) != "" {
		code = "suite_no_structured_output"
	}
	return fmt.Sprintf("code=%s packages=%d tests=%d passed=%d failed=%d skipped=%d", code, packages, tests, passed, failed, skipped)
}
func digestText(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func repoTestStartResponse(op repositorytest.Operation) *workspacev1.StartRepositoryTestResponse {
	r := repoTestResponse(op)
	return &workspacev1.StartRepositoryTestResponse{Success: true, OperationId: r.OperationId, CaseId: r.CaseId, BaseTreeDigest: r.BaseTreeDigest, SuiteId: r.SuiteId, SuiteDigest: r.SuiteDigest, Outcome: r.Outcome, ResultDigest: r.ResultDigest, SourceIntactBefore: r.SourceIntactBefore, SourceIntactAfter: r.SourceIntactAfter, CleanupComplete: r.CleanupComplete, CleanupDigest: r.CleanupDigest, Detail: r.Detail}
}
func repoTestWaitResponse(op repositorytest.Operation) *workspacev1.WaitRepositoryTestResponse {
	r := repoTestResponse(op)
	return &workspacev1.WaitRepositoryTestResponse{Success: true, OperationId: r.OperationId, CaseId: r.CaseId, BaseTreeDigest: r.BaseTreeDigest, SuiteId: r.SuiteId, SuiteDigest: r.SuiteDigest, Outcome: r.Outcome, ResultDigest: r.ResultDigest, SourceIntactBefore: r.SourceIntactBefore, SourceIntactAfter: r.SourceIntactAfter, CleanupComplete: r.CleanupComplete, CleanupDigest: r.CleanupDigest, Detail: r.Detail}
}
func repoTestResponse(op repositorytest.Operation) *workspacev1.StartRepositoryTestResponse {
	return &workspacev1.StartRepositoryTestResponse{OperationId: op.ID, CaseId: op.Request.CaseID, BaseTreeDigest: op.Request.BaseTreeDigest, SuiteId: op.Request.SuiteID, SuiteDigest: op.Request.SuiteDigest, Outcome: wireRepositoryTestOutcome(op.Outcome), ResultDigest: op.Result.ResultDigest, SourceIntactBefore: op.Result.SourceIntactBefore, SourceIntactAfter: op.Result.SourceIntactAfter, CleanupComplete: op.Result.CleanupComplete, CleanupDigest: op.Result.CleanupDigest, Detail: op.Result.Detail}
}
func wireRepositoryTestOutcome(outcome repositorytest.Outcome) workspacev1.RepositoryTestOutcome {
	switch outcome {
	case repositorytest.Running:
		return workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_RUNNING
	case repositorytest.Passed:
		return workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED
	case repositorytest.Failed:
		return workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_FAILED
	case repositorytest.Interrupted:
		return workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_INTERRUPTED
	default:
		return workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_INFRASTRUCTURE_FAILED
	}
}
