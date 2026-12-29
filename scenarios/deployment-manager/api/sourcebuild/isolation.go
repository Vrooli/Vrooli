package sourcebuild

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/vrooli/api-core/discovery"
)

const (
	PackageFileName       = "source-package.tar.gz"
	sandboxOutputFileName = ".deployment-manager-source-package.tar.gz"
	maxPackageBytes       = 512 << 20
	maxHTTPBodyBytes      = 1 << 20
)

// Isolation runs the fixed packaging command against a pinned source tree in
// a managed execution boundary and copies the result to OutputPath. It must
// never fall back to host execution.
type Isolation interface {
	Run(ctx context.Context, req IsolationRun) (IsolationOutcome, error)
}

type IsolationRun struct {
	SourceDir  string
	OutputPath string
	Timeout    time.Duration
}

type IsolationOutcome struct {
	ArtifactPath string
	SandboxID    string
	Backend      string
	Level        string
	Enforcements []string
}

// WorkspaceSandboxIsolation is the production managed execution path. It uses
// workspace-sandbox's protected process containment with full filesystem
// isolation, no network, no host home and a sanitized environment.
type WorkspaceSandboxIsolation struct {
	BaseURL    string
	Client     *http.Client
	ResolveURL func(context.Context) (string, error)
}

func NewWorkspaceSandboxIsolation() *WorkspaceSandboxIsolation {
	return &WorkspaceSandboxIsolation{
		ResolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "workspace-sandbox")
		},
	}
}

func (w *WorkspaceSandboxIsolation) Run(ctx context.Context, req IsolationRun) (IsolationOutcome, error) {
	if strings.TrimSpace(req.SourceDir) == "" || strings.TrimSpace(req.OutputPath) == "" {
		return IsolationOutcome{}, newError(CodeInvalidRequest, "isolation requires a source directory and output path", nil)
	}
	base, err := w.baseURL(ctx)
	if err != nil {
		return IsolationOutcome{}, newPrerequisite("workspace-sandbox managed isolation: " + err.Error())
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: timeout + 30*time.Second}
	}

	createBody := map[string]any{
		"name":        "deployment-manager-source-package",
		"projectRoot": req.SourceDir,
		"scopePath":   req.SourceDir,
		"noLock":      true,
		"owner":       "deployment-manager-source-build",
		"ownerType":   "user",
		"tags":        []string{"deployment-manager-source-build"},
	}
	status, payload, err := doJSON(ctx, client, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/sandboxes", createBody)
	if err != nil {
		return IsolationOutcome{}, newPrerequisite("workspace-sandbox managed isolation is unavailable: " + err.Error())
	}
	if status == http.StatusNotFound || status >= 500 {
		return IsolationOutcome{}, newPrerequisite(fmt.Sprintf("workspace-sandbox managed isolation returned HTTP %d", status))
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return IsolationOutcome{}, newError(CodeBuildFailed, fmt.Sprintf("create isolated build workspace failed with HTTP %d", status), nil)
	}
	var sandbox struct {
		ID        string `json:"id"`
		MergedDir string `json:"mergedDir"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(payload, &sandbox); err != nil || sandbox.ID == "" || sandbox.MergedDir == "" {
		return IsolationOutcome{}, newPrerequisite("workspace-sandbox did not return an active isolated workspace")
	}
	defer deleteSandbox(base, sandbox.ID)

	deny := false
	execBody := map[string]any{
		"command": "tar",
		"args": []string{
			"--sort=name", "--mtime=@0", "--owner=0", "--group=0", "--numeric-owner",
			"-czf", "/workspace/" + sandboxOutputFileName,
			"-C", "/workspace", "--exclude=./" + sandboxOutputFileName, ".",
		},
		"workingDir":      "/workspace",
		"env":             map[string]string{"GZIP": "-n", "HOME": "/tmp", "TMPDIR": "/tmp"},
		"allowNetwork":    &deny,
		"isolationLevel":  "full",
		"executionMode":   "protected",
		"disableHostHome": true,
		"timeoutSec":      int(timeout / time.Second),
		"memoryLimitMB":   2048,
		"maxProcesses":    64,
	}
	status, payload, err = doJSON(ctx, client, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/sandboxes/"+sandbox.ID+"/exec", execBody)
	if err != nil {
		if ctx.Err() != nil {
			return IsolationOutcome{}, newError(CodeBuildFailed, "isolated source package build timed out", ctx.Err())
		}
		return IsolationOutcome{}, newPrerequisite("workspace-sandbox managed execution is unavailable: " + err.Error())
	}
	if status == http.StatusNotFound || status >= 500 || status == http.StatusConflict {
		return IsolationOutcome{}, newPrerequisite(fmt.Sprintf("workspace-sandbox protected isolation is unavailable (HTTP %d)", status))
	}
	if status != http.StatusOK {
		return IsolationOutcome{}, newError(CodeBuildFailed, fmt.Sprintf("isolated source package build returned HTTP %d", status), nil)
	}
	var result struct {
		ExitCode    int                `json:"exitCode"`
		Stderr      string             `json:"stderr"`
		Containment *containmentReport `json:"containment"`
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return IsolationOutcome{}, newPrerequisite("workspace-sandbox returned an unreadable execution receipt")
	}
	if result.ExitCode != 0 {
		stderr := strings.TrimSpace(result.Stderr)
		if result.ExitCode == 127 || strings.Contains(strings.ToLower(stderr), "not found") || strings.Contains(strings.ToLower(stderr), "no such file") {
			return IsolationOutcome{}, newPrerequisite("tar inside the isolated build environment is required; Vrooli basic install does not embed build toolchains")
		}
		if len(stderr) > 512 {
			stderr = stderr[:512]
		}
		return IsolationOutcome{}, newError(CodeBuildFailed, fmt.Sprintf("isolated source package build failed with exit code %d: %s", result.ExitCode, stderr), nil)
	}
	if err := requireProtectedContainment(result.Containment); err != nil {
		return IsolationOutcome{}, err
	}

	source := filepath.Join(sandbox.MergedDir, sandboxOutputFileName)
	if err := copyRegularFile(source, req.OutputPath, maxPackageBytes); err != nil {
		if typed, ok := err.(*Error); ok {
			return IsolationOutcome{}, typed
		}
		return IsolationOutcome{}, newError(CodeBuildFailed, "read isolated source package artifact failed", err)
	}
	return IsolationOutcome{
		ArtifactPath: req.OutputPath,
		SandboxID:    sandbox.ID,
		Backend:      result.Containment.Backend,
		Level:        result.Containment.Level,
		Enforcements: append([]string(nil), result.Containment.Enforcements...),
	}, nil
}

type containmentReport struct {
	Level        string   `json:"level"`
	Backend      string   `json:"backend"`
	Enforcements []string `json:"enforcements"`
	Mode         string   `json:"mode"`
	Gaps         []string `json:"gaps"`
}

func requireProtectedContainment(containment *containmentReport) error {
	if containment == nil || containment.Mode != "protected" || containment.Backend == "" || containment.Backend == "none" || len(containment.Gaps) > 0 {
		return newPrerequisite("workspace-sandbox protected process containment is required for source builds")
	}
	if !slices.Contains(containment.Enforcements, "network-deny") ||
		(!slices.Contains(containment.Enforcements, "filesystem-write-containment") && !slices.Contains(containment.Enforcements, "workspace-write-policy")) {
		return newPrerequisite("workspace-sandbox must enforce network-deny and filesystem containment for source builds")
	}
	return nil
}

func (w *WorkspaceSandboxIsolation) baseURL(ctx context.Context) (string, error) {
	base := strings.TrimSpace(w.BaseURL)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("WORKSPACE_SANDBOX_URL"))
	}
	if base == "" && w.ResolveURL != nil {
		resolved, err := w.ResolveURL(ctx)
		if err != nil {
			return "", err
		}
		base = resolved
	}
	if base == "" {
		return "", fmt.Errorf("workspace-sandbox address is unknown")
	}
	return shared.ValidateServiceURL(base)
}

func doJSON(ctx context.Context, client *http.Client, method, endpoint string, body any) (int, []byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxHTTPBodyBytes))
	if err != nil {
		return response.StatusCode, nil, err
	}
	return response.StatusCode, payload, nil
}

func deleteSandbox(base, id string) {
	if id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, strings.TrimRight(base, "/")+"/api/v1/sandboxes/"+id, nil)
	if err != nil {
		return
	}
	response, err := http.DefaultClient.Do(request)
	if err == nil {
		response.Body.Close()
	}
}

func copyRegularFile(source, dest string, limit int64) error {
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() {
		return newError(CodeBuildFailed, "isolated build did not produce a regular source package", err)
	}
	if info.Size() <= 0 || info.Size() > limit {
		return newError(CodeBuildFailed, "isolated source package has an unsupported size", nil)
	}
	in, err := os.Open(source)
	if err != nil {
		return newError(CodeBuildFailed, "open isolated source package failed", err)
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return newError(CodeBuildFailed, "create source package output directory failed", err)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return newError(CodeBuildFailed, "create source package output failed", err)
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, limit+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n != info.Size() {
		_ = os.Remove(dest)
		return newError(CodeBuildFailed, "copy isolated source package failed", copyErr)
	}
	return nil
}
