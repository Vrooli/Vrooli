package serviceprincipals

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"scenario-authenticator/cli/internal/principalsync"
)

const authenticator = "scenario-authenticator"

type runScenarioCommand func(context.Context, string, string, ...string) ([]byte, error)

type retainedEnrollment struct {
	root, priorID string
	run           runScenarioCommand
	progress      io.Writer
	probe         func(context.Context, int, string) bool
}

type runtimeArchive struct {
	ID, SourceDir, RuntimeDir, BuildIdentity, StateContract, ServiceManifestSHA256 string
	Interpreters                                                                   []runtimeInterpreter
}

type runtimeInterpreter struct {
	Command, Path, SHA256 string
}

type servingRuntime struct {
	Scenario struct {
		Status  string         `json:"status"`
		Health  string         `json:"health_status"`
		Build   string         `json:"build_identity"`
		Release string         `json:"runtime_release_id"`
		Ports   map[string]int `json:"ports"`
		Start   struct {
			ID     string `json:"operation_id"`
			Status string `json:"status"`
		} `json:"start_operation"`
	} `json:"scenario"`
}

func (s servingRuntime) ready(build string) bool {
	return s.Scenario.Status == "running" && s.Scenario.Health == "healthy" && s.Scenario.Build == build
}

func (e retainedEnrollment) endpointsReady(ctx context.Context, status servingRuntime, build string) bool {
	if !status.ready(build) {
		return false
	}
	probe := e.probe
	if probe == nil {
		probe = localBuildReady
	}
	return probe(ctx, status.Scenario.Ports["API_PORT"], build) &&
		probe(ctx, status.Scenario.Ports["UI_PORT"], build)
}

func localBuildReady(ctx context.Context, port int, build string) bool {
	if port <= 0 || port > 65535 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/health", port), nil)
	if err != nil {
		return false
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var health struct {
		Ready bool   `json:"readiness"`
		Build string `json:"build_identity"`
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&health) == nil &&
		health.Ready && health.Build == build
}

func (s servingRuntime) selection() string {
	if s.Scenario.Release == "" {
		return "source"
	}
	return s.Scenario.Release
}

func runVrooli(ctx context.Context, root, nodeDir string, args ...string) ([]byte, error) {
	binary, err := exec.LookPath("vrooli")
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, binary, append([]string{"scenario"}, args...)...)
	command.Dir = root
	command.Env = append(os.Environ(), "VROOLI_ROOT="+root)
	if nodeDir != "" {
		command.Env = append(command.Env, "PATH="+nodeDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		detail := strings.TrimSpace(stderr.String() + "\n" + string(out))
		return nil, fmt.Errorf("vrooli scenario %s: %w: %s", args[0], err, detail)
	}
	return out, nil
}

func (e retainedEnrollment) verify(ctx context.Context, id string, result *runtimeArchive) error {
	return e.query(ctx, result, "verify-runtime", authenticator, id, "--json")
}

func (e retainedEnrollment) status(ctx context.Context) (servingRuntime, error) {
	var status servingRuntime
	err := e.query(ctx, &status, "status", authenticator, "--json")
	return status, err
}

func (e retainedEnrollment) query(ctx context.Context, result any, args ...string) error {
	out, err := e.run(ctx, e.root, "", args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, result); err != nil {
		return fmt.Errorf("decode scenario %s receipt: %w", args[0], err)
	}
	return nil
}

func (e retainedEnrollment) restart(ctx context.Context, next, expected string) error {
	_, err := e.run(ctx, e.root, "", "restart", authenticator, "--runtime-release", next, "--expected-runtime-release", expected, "--json")
	return err
}

func (e retainedEnrollment) Activate(ctx context.Context, change principalsync.PolicyChange) (principalsync.Activation, error) {
	var result principalsync.Activation
	var prior runtimeArchive
	if err := e.verify(ctx, e.priorID, &prior); err != nil {
		return result, fmt.Errorf("verify recovery archive before changing policy: %w", err)
	}
	if prior.ID != e.priorID || !filepath.IsAbs(prior.RuntimeDir) ||
		filepath.Join(prior.SourceDir, ".vrooli", "service.json") != filepath.Clean(change.Path) {
		return result, errors.New("the recovery archive does not bind this service manifest")
	}
	if err := prior.matchesPolicy(change.Before); err != nil {
		return result, err
	}
	before, err := e.status(ctx)
	if err != nil {
		return result, err
	}
	expected := before.selection()
	if !before.terminalStart() ||
		(expected != "source" && expected != prior.ID) ||
		(expected == "source" && !e.endpointsReady(ctx, before, prior.BuildIdentity)) ||
		(expected != "source" && !e.endpointsReady(ctx, before, "sha256:"+prior.ID)) {
		return result, errors.New("the recovery archive does not match the currently serving Authenticator")
	}
	priorFiles, err := prior.fileManifest()
	if err != nil {
		return result, err
	}
	nodeDir, err := prior.nodeDir()
	if err != nil {
		return result, err
	}
	help, err := e.run(ctx, e.root, "", "capture-runtime", "--help")
	if err != nil {
		return result, err
	}
	if !bytes.Contains(help, []byte("--artifact-dir")) {
		return result, errors.New("the vrooli control-plane CLI lacks staged runtime capture support")
	}
	stage, err := stageRuntime(prior.RuntimeDir)
	if err != nil {
		return result, fmt.Errorf("stage verified runtime: %w", err)
	}
	defer os.RemoveAll(stage)
	result.RecoveryFile, err = saveRecoveryPolicy(change)
	if err != nil {
		return result, err
	}
	if e.progress != nil {
		fmt.Fprintf(e.progress, "Prior Authenticator policy %s, recovery release %s\n", result.RecoveryFile, prior.ID)
	}
	if err := change.Write(); err != nil {
		return result, err
	}
	result.Written = true

	next, err := e.capture(ctx, prior, before, nodeDir, stage, change.After, priorFiles)
	if err != nil {
		return result, errors.Join(err, change.Restore())
	}
	result.Release = next.ID
	if e.progress != nil {
		fmt.Fprintf(e.progress, "Activator is selecting Authenticator release %s from %s\n", next.ID, expected)
	}
	activationErr := e.restart(ctx, next.ID, expected)
	verifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	current, inspectErr := e.settledStatus(verifyCtx)
	if inspectErr != nil {
		return result, errors.Join(activationErr, fmt.Errorf("reconcile retained Authenticator start before recovery: %w", inspectErr))
	}
	if e.endpointsReady(verifyCtx, current, "sha256:"+next.ID) && current.selection() == next.ID &&
		current.Scenario.Start.ID != before.Scenario.Start.ID && current.Scenario.Start.Status == "succeeded" {
		result.Restarted = true
		return result, nil
	}
	if activationErr == nil {
		activationErr = errors.New("Authenticator did not confirm the applied policy on the expected retained build")
	}
	if err := e.restore(verifyCtx, change, prior, next, before, current); err != nil {
		return result, errors.Join(activationErr, err)
	}
	return result, fmt.Errorf("retained enrollment failed and the prior policy and runtime were restored: %w", activationErr)
}

func (e retainedEnrollment) capture(ctx context.Context, prior runtimeArchive, before servingRuntime, nodeDir, stage, after string, oldFiles []byte) (runtimeArchive, error) {
	var next runtimeArchive
	out, err := e.run(ctx, e.root, nodeDir, "capture-runtime", authenticator, "--artifact-dir", stage, "--json")
	if err != nil {
		return next, err
	}
	if err := json.Unmarshal(out, &next); err != nil {
		return next, fmt.Errorf("decode retained capture receipt: %w", err)
	}
	var verified runtimeArchive
	if !validReleaseID(next.ID) || next.ID == prior.ID {
		return next, errors.New("capture did not produce a distinct policy-bound release")
	}
	if err := e.verify(ctx, next.ID, &verified); err != nil {
		return next, err
	}
	if verified.ID != next.ID || verified.SourceDir != prior.SourceDir ||
		verified.StateContract != prior.StateContract || verified.BuildIdentity != before.Scenario.Build {
		return next, errors.New("captured release lost the original runtime provenance")
	}
	if err := verified.matchesPolicy(after); err != nil {
		return next, err
	}
	files, err := verified.fileManifest()
	if err != nil {
		return next, err
	}
	verifiedNode, err := verified.nodeDir()
	if err != nil {
		return next, err
	}
	if !bytes.Equal(files, oldFiles) || !slices.Equal(prior.Interpreters, verified.Interpreters) || nodeDir != verifiedNode {
		return next, errors.New("captured policy changed the verified runtime files or interpreter")
	}
	return verified, nil
}

func (e retainedEnrollment) settledStatus(ctx context.Context) (servingRuntime, error) {
	status, err := e.status(ctx)
	if err != nil {
		return status, err
	}
	if status.terminalStart() {
		return status, nil
	}
	if status.Scenario.Start.Status != "running" {
		return status, errors.New("Authenticator start has no confirmed terminal verdict")
	}
	// Wait may report the operation's failure as its own nonzero exit.
	_, waitErr := e.run(ctx, e.root, "", "wait", authenticator, "--json", "--timeout", "100")
	status, err = e.status(ctx)
	if err != nil || !status.terminalStart() {
		return status, errors.Join(waitErr, err, errors.New("Authenticator start has no confirmed terminal verdict"))
	}
	return status, nil
}

func (s servingRuntime) terminalStart() bool {
	return s.Scenario.Start.ID != "" && slices.Contains([]string{"succeeded", "failed", "abandoned"}, s.Scenario.Start.Status)
}

func (e retainedEnrollment) restore(ctx context.Context, change principalsync.PolicyChange, prior, next runtimeArchive, before, current servingRuntime) error {
	if e.endpointsReady(ctx, current, before.Scenario.Build) && current.Scenario.Start.ID == before.Scenario.Start.ID {
		return change.Restore()
	}
	if release := current.selection(); release != before.selection() && release != next.ID {
		return errors.New("Authenticator changed runtime outside this enrollment; retained policy recovery needs owner reconciliation")
	}
	if err := change.Restore(); err != nil {
		return fmt.Errorf("restore the prior policy without overwriting concurrent edits: %w", err)
	}
	err := e.restart(ctx, prior.ID, next.ID)
	if err != nil && strings.Contains(err.Error(), "retained runtime selection conflict") {
		// The lifecycle may already have restored the previous selection.
		err = e.restart(ctx, prior.ID, before.selection())
	}
	status, stateErr := e.settledStatus(ctx)
	if stateErr != nil || !e.endpointsReady(ctx, status, "sha256:"+prior.ID) || status.selection() != prior.ID {
		return errors.Join(err, stateErr, errors.New("prior policy restored but the recovery archive is not confirmed serving"))
	}
	return nil
}

func (archive runtimeArchive) matchesPolicy(text string) error {
	var policy any
	if err := json.Unmarshal([]byte(text), &policy); err != nil {
		return err
	}
	normalized, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(normalized)) != archive.ServiceManifestSHA256 {
		return errors.New("retained release does not bind the reviewed policy")
	}
	return nil
}

func (archive runtimeArchive) fileManifest() ([]byte, error) {
	manifest, err := os.ReadFile(filepath.Join(filepath.Dir(archive.RuntimeDir), "manifest.json"))
	if err != nil {
		return nil, err
	}
	var files struct {
		Files json.RawMessage `json:"files"`
	}
	if err := json.Unmarshal(manifest, &files); err != nil {
		return nil, err
	}
	if len(files.Files) == 0 {
		return nil, errors.New("retained archive has no file inventory")
	}
	return files.Files, nil
}

func (archive runtimeArchive) nodeDir() (string, error) {
	for _, interpreter := range archive.Interpreters {
		if interpreter.Command == "node" && filepath.IsAbs(interpreter.Path) && validReleaseID(interpreter.SHA256) {
			return filepath.Dir(interpreter.Path), nil
		}
	}
	return "", errors.New("retained archive has no pinned native Node interpreter")
}

func validReleaseID(id string) bool {
	_, err := hex.DecodeString(id)
	return err == nil && len(id) == 64 && strings.ToLower(id) == id
}

func stageRuntime(source string) (string, error) {
	stage, err := os.MkdirTemp("", "scenario-authenticator-runtime-")
	if err != nil {
		return "", err
	}
	if err := os.CopyFS(stage, os.DirFS(source)); err != nil {
		return "", errors.Join(err, os.RemoveAll(stage))
	}
	// CopyFS preserves relative links and execute bits. Retained capture also
	// compares all permission bits, so preserve the archive's modes exactly.
	err = fs.WalkDir(os.DirFS(source), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == "." || entry.Type()&os.ModeSymlink != 0 {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return os.Chmod(filepath.Join(stage, filepath.FromSlash(path)), info.Mode().Perm())
	})
	if err != nil {
		return "", errors.Join(err, os.RemoveAll(stage))
	}
	return stage, nil
}

func saveRecoveryPolicy(change principalsync.PolicyChange) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(change.Path), ".service-principal-recovery-*.json")
	if err != nil {
		return "", err
	}
	path := file.Name()
	_, writeErr := file.WriteString(change.Before)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return "", errors.Join(err, os.Remove(path))
	}
	return path, nil
}
