package sourcebuild

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/vrooli/api-core/discovery"
)

const (
	PackageFileName     = "component.tar.gz"
	EntryFileName       = "entry.json"
	SignedEntryFileName = "entry.signed.json"
	StartCheckFileName  = "started.json"
	maxPackageBytes     = 512 << 20
	maxEntryBytes       = 1 << 20
	maxHTTPBodyBytes    = 1 << 20
	maxIsolationOutput  = 64 << 10
)

// Isolation runs one fixed builder command against a pinned source tree in a
// managed execution boundary and copies declared output files back. It must
// never fall back to host execution.
type Isolation interface {
	Run(ctx context.Context, req IsolationRun) (IsolationOutcome, error)
}

type IsolationRun struct {
	SourceDir       string
	OutputDir       string
	Command         string
	Args            []string
	Env             map[string]string
	Outputs         []string
	OptionalOutputs []string
	Timeout         time.Duration
	// Toolchain names the trusted builder bundle for fixed owner commands.
	Toolchain *TrustedBuilder
	// ExpectedToolchainIdentity is the builder identity bound into the
	// execution review. When set, launch refuses any toolchain mismatch.
	ExpectedToolchainIdentity string
	// WritablePaths are workspace-relative build-only directories. The source
	// tree is bound read-only and only these paths are writable inside the
	// sandbox.
	WritablePaths []string
}

type IsolationOutcome struct {
	OutputDir    string
	SandboxID    string
	Backend      string
	Level        string
	Enforcements []string
	Stdout       string
}

// WorkspaceSandboxIsolation is the production managed execution path. It uses
// workspace-sandbox's protected process containment with full filesystem
// isolation, no network, no host home and a sanitized environment. The builder
// command is an existing fixed owner (`vrooli scenario package`), never a shell.
type WorkspaceSandboxIsolation struct {
	BaseURL          string
	Client           *http.Client
	ResolveURL       func(context.Context) (string, error)
	ToolchainRoot    string
	Toolchain        *TrustedBuilder
	ResolveToolchain func(context.Context) (*TrustedBuilder, error)
}

func NewWorkspaceSandboxIsolation() *WorkspaceSandboxIsolation {
	return &WorkspaceSandboxIsolation{
		ResolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "workspace-sandbox")
		},
	}
}

var allowedIsolationCommands = map[string]bool{"vrooli": true, "tar": true}

func (w *WorkspaceSandboxIsolation) Run(ctx context.Context, req IsolationRun) (IsolationOutcome, error) {
	if strings.TrimSpace(req.SourceDir) == "" || strings.TrimSpace(req.OutputDir) == "" {
		return IsolationOutcome{}, newError(CodeInvalidRequest, "isolation requires a source directory and output directory", nil)
	}
	command := strings.TrimSpace(req.Command)
	if command == "" || filepath.Base(command) != command || !allowedIsolationCommands[command] {
		return IsolationOutcome{}, newError(CodeInvalidRequest, "isolation command is not an allowlisted builder owner", nil)
	}
	if _, err := validateOutputNames(append(append([]string(nil), req.Outputs...), req.OptionalOutputs...)); err != nil {
		return IsolationOutcome{}, err
	}
	if err := validateWritablePaths(req.WritablePaths); err != nil {
		return IsolationOutcome{}, err
	}

	actualCommand := command
	var toolchain *TrustedBuilder
	if command == "vrooli" {
		var err error
		toolchain = req.Toolchain
		if toolchain == nil {
			toolchain, err = w.resolveToolchain(ctx)
		}
		if err != nil {
			return IsolationOutcome{}, newPrerequisite("trusted source builder toolchain is unavailable: " + err.Error())
		}
		if err := validateTrustedBuilder(toolchain); err != nil {
			return IsolationOutcome{}, newPrerequisite("trusted source builder toolchain is unusable: " + err.Error())
		}
		actualCommand = toolchain.Executable
	} else {
		actualCommand = "/usr/bin/tar"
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
	if command == "vrooli" {
		if err := checkWorkspaceSandboxSupport(ctx, client, base); err != nil {
			return IsolationOutcome{}, newPrerequisite("workspace-sandbox service is incompatible with trusted builder isolation: " + err.Error())
		}
		if req.ExpectedToolchainIdentity != "" && toolchain.Identity != req.ExpectedToolchainIdentity {
			return IsolationOutcome{}, newError(CodeExecutionReviewMismatch, "trusted builder toolchain changed after execution review; inspect the source again", nil)
		}
	}

	createBody := map[string]any{
		"name":        "deployment-manager-source-build",
		"projectRoot": req.SourceDir,
		"scopePath":   req.SourceDir,
		"noLock":      true,
		"owner":       "deployment-manager-source-build",
		"ownerType":   "user",
		"tags":        []string{"deployment-manager-source-build"},
	}
	if toolchain != nil && len(toolchain.AuxiliaryRoots) > 0 {
		createBody["auxiliaryRoots"] = append([]string(nil), toolchain.AuxiliaryRoots...)
	}
	if len(req.WritablePaths) > 0 {
		createBody["behavior"] = map[string]any{
			"writePolicy": map[string]any{"paths": append([]string(nil), req.WritablePaths...)},
		}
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
	if err := createWritablePaths(ctx, client, base, sandbox.ID, req.WritablePaths); err != nil {
		return IsolationOutcome{}, err
	}

	// Only an explicit sanitized environment is passed; parent credentials and
	// host home never cross into the build boundary. Toolchain-owned values are
	// applied last so caller arguments cannot redirect PATH or GOROOT.
	env := map[string]string{"HOME": "/tmp", "TMPDIR": "/tmp", "LC_ALL": "C", "LANG": "C"}
	for k, v := range req.Env {
		if !safeEnvName(k) {
			return IsolationOutcome{}, newError(CodeInvalidRequest, "isolation environment variable name is invalid", nil)
		}
		env[k] = v
	}
	if toolchain != nil {
		for k, v := range toolchain.Env {
			if !safeEnvName(k) {
				return IsolationOutcome{}, newPrerequisite("trusted source builder toolchain environment is invalid")
			}
			env[k] = v
		}
	}
	if command == "vrooli" {
		// The builder binary is explicitly provisioned and mounted read-only.
		// Disable checkout freshness re-exec so it never compiles or mutates a
		// host checkout from inside the isolated build.
		env["VROOLI_LOCAL_REFRESH"] = "0"
	}
	deny := false
	execBody := map[string]any{
		"command":         actualCommand,
		"args":            append([]string(nil), req.Args...),
		"workingDir":      "/workspace",
		"env":             env,
		"allowNetwork":    &deny,
		"isolationLevel":  "full",
		"executionMode":   "protected",
		"disableHostHome": true,
		"timeoutSec":      int(timeout / time.Second),
		"memoryLimitMB":   2048,
		"maxProcesses":    64,
	}
	if toolchain != nil {
		policyFiles := make([]map[string]string, 0, len(toolchain.PolicyFiles))
		for _, file := range toolchain.PolicyFiles {
			policyFiles = append(policyFiles, map[string]string{
				"source": file.Source, "target": file.Target, "sha256": toolchain.PolicyHashes[file.Source],
			})
		}
		if len(policyFiles) > 0 {
			execBody["policyFiles"] = policyFiles
		}
		toolchainRoots := make([]map[string]string, 0, len(toolchain.ToolchainRoots))
		for _, root := range toolchain.ToolchainRoots {
			toolchainRoots = append(toolchainRoots, map[string]string{
				"name": root.Name, "source": root.Source,
			})
		}
		if len(toolchainRoots) > 0 {
			execBody["toolchains"] = toolchainRoots
		}
	}
	status, payload, err = doJSON(ctx, client, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/sandboxes/"+sandbox.ID+"/exec", execBody)
	if err != nil {
		if ctx.Err() != nil {
			return IsolationOutcome{}, newError(CodeBuildFailed, "isolated source build timed out", ctx.Err())
		}
		return IsolationOutcome{}, newPrerequisite("workspace-sandbox managed execution is unavailable: " + err.Error())
	}
	if status == http.StatusNotFound || status >= 500 || status == http.StatusConflict {
		return IsolationOutcome{}, newPrerequisite(fmt.Sprintf("workspace-sandbox protected isolation is unavailable (HTTP %d)", status))
	}
	if status != http.StatusOK {
		return IsolationOutcome{}, newError(CodeBuildFailed, fmt.Sprintf("isolated source build returned HTTP %d", status), nil)
	}
	var result struct {
		ExitCode    int                `json:"exitCode"`
		Stdout      string             `json:"stdout"`
		Stderr      string             `json:"stderr"`
		TimedOut    bool               `json:"timedOut"`
		Containment *containmentReport `json:"containment"`
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return IsolationOutcome{}, newPrerequisite("workspace-sandbox returned an unreadable execution receipt")
	}
	if result.TimedOut {
		return IsolationOutcome{}, newError(CodeBuildFailed, "isolated source build timed out", nil)
	}
	if result.ExitCode != 0 {
		stderr := boundedText(result.Stderr)
		if result.ExitCode == 127 || result.ExitCode == 126 || missingToolOutput(stderr) {
			detail := "; Vrooli basic install does not embed build toolchains"
			if stderr != "" {
				detail = ": " + stderr
			}
			return IsolationOutcome{}, newPrerequisite("source builder toolchain is required inside the isolated build environment" + detail)
		}
		return IsolationOutcome{}, newError(CodeBuildFailed, fmt.Sprintf("isolated source build failed with exit code %d: %s", result.ExitCode, stderr), nil)
	}
	if err := requireProtectedContainment(result.Containment); err != nil {
		return IsolationOutcome{}, err
	}
	if toolchain != nil {
		current, verifyErr := ResolveTrustedBuilder(toolchain.Root)
		if verifyErr != nil || current.Identity != toolchain.Identity {
			return IsolationOutcome{}, newError(CodeExecutionReviewMismatch, "trusted builder toolchain changed during the protected build; refusing the artifact", verifyErr)
		}
	}

	if err := os.MkdirAll(req.OutputDir, 0700); err != nil {
		return IsolationOutcome{}, newError(CodeBuildFailed, "create source build output directory failed", err)
	}
	if _, err := os.ReadDir(req.OutputDir); err != nil {
		return IsolationOutcome{}, newError(CodeBuildFailed, "read source build output directory failed", err)
	}
	for _, name := range req.Outputs {
		if err := fetchSandboxOutput(ctx, client, base, sandbox.ID, name, filepath.Join(req.OutputDir, filepath.Base(name)), maxPackageBytes); err != nil {
			return IsolationOutcome{}, err
		}
	}
	for _, name := range req.OptionalOutputs {
		if err := fetchSandboxOutput(ctx, client, base, sandbox.ID, name, filepath.Join(req.OutputDir, filepath.Base(name)), maxEntryBytes); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return IsolationOutcome{}, err
		}
	}
	return IsolationOutcome{
		OutputDir:    req.OutputDir,
		SandboxID:    sandbox.ID,
		Backend:      result.Containment.Backend,
		Level:        result.Containment.Level,
		Enforcements: append([]string(nil), result.Containment.Enforcements...),
		Stdout:       boundedText(result.Stdout),
	}, nil
}

const workspaceSandboxToolchainEnforcement = "read-only-toolchain-roots"

// CheckWorkspaceSandbox reports whether the configured Workspace Sandbox
// service advertises the protected execution contract required by source
// builds, including the fixed read-only toolchain root capability.
func (w *WorkspaceSandboxIsolation) CheckWorkspaceSandbox(ctx context.Context) error {
	base, err := w.baseURL(ctx)
	if err != nil {
		return err
	}
	timeout := 15 * time.Second
	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return checkWorkspaceSandboxSupport(ctx, client, base)
}

func checkWorkspaceSandboxSupport(ctx context.Context, client *http.Client, base string) error {
	status, payload, err := doJSON(ctx, client, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/driver/containment", nil)
	if err != nil {
		return fmt.Errorf("workspace-sandbox containment probe is unavailable: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("workspace-sandbox containment probe returned HTTP %d", status)
	}
	var info struct {
		Backend      string   `json:"backend"`
		Available    bool     `json:"available"`
		Enforcements []string `json:"enforcements"`
		Error        string   `json:"error"`
	}
	if err := json.Unmarshal(payload, &info); err != nil {
		return fmt.Errorf("workspace-sandbox returned an unreadable containment capability report")
	}
	if !info.Available || info.Backend == "" || info.Backend == "none" {
		detail := info.Error
		if detail == "" {
			detail = "protected containment is unavailable"
		}
		return fmt.Errorf("workspace-sandbox protected containment is unavailable: %s", detail)
	}
	for _, required := range []string{"network-deny", "read-only-policy-files", workspaceSandboxToolchainEnforcement} {
		if !slices.Contains(info.Enforcements, required) {
			if required == workspaceSandboxToolchainEnforcement {
				return fmt.Errorf("workspace-sandbox does not advertise %s; deploy or restart workspace-sandbox with trusted builder support", required)
			}
			return fmt.Errorf("workspace-sandbox containment lacks %s", required)
		}
	}
	if !slices.Contains(info.Enforcements, "filesystem-write-containment") && !slices.Contains(info.Enforcements, "workspace-write-policy") {
		return fmt.Errorf("workspace-sandbox containment lacks filesystem containment")
	}
	return nil
}

// CheckBuilderToolchain reports whether the provisioned trusted builder can be
// resolved without executing or installing anything.
func (w *WorkspaceSandboxIsolation) CheckBuilderToolchain(ctx context.Context) error {
	_, err := w.BuilderToolchainIdentity(ctx)
	return err
}

// BuilderToolchainIdentity returns the content-bound identity digest of the
// provisioned trusted builder, or an error when it is unusable.
func (w *WorkspaceSandboxIsolation) BuilderToolchainIdentity(ctx context.Context) (string, error) {
	tb, err := w.resolveToolchain(ctx)
	if err != nil {
		return "", err
	}
	if err := validateTrustedBuilder(tb); err != nil {
		return "", err
	}
	return tb.Identity, nil
}

func (w *WorkspaceSandboxIsolation) resolveToolchain(ctx context.Context) (*TrustedBuilder, error) {
	if w.Toolchain != nil {
		return w.Toolchain, nil
	}
	if w.ResolveToolchain != nil {
		return w.ResolveToolchain(ctx)
	}
	return ResolveTrustedBuilder(w.ToolchainRoot)
}

func validateTrustedBuilder(tb *TrustedBuilder) error {
	if tb == nil {
		return fmt.Errorf("trusted builder is not configured")
	}
	if !filepath.IsAbs(tb.Root) || filepath.Clean(tb.Root) != tb.Root || tb.Root == "/" {
		return fmt.Errorf("trusted builder root must be an absolute clean directory")
	}
	if tb.Executable != filepath.ToSlash(filepath.Join(builderSandboxRoot, "bin", "vrooli")) {
		return fmt.Errorf("trusted builder executable must be the fixed builder owner path")
	}
	if len(tb.BuilderSHA256) != 64 || len(tb.GoRootDigest) != 64 || len(tb.Identity) != 64 || !trustedGoVersionPattern.MatchString(tb.GoVersion) {
		return fmt.Errorf("trusted builder requires content-bound binary and Go identities")
	}
	if len(tb.PolicyFiles) != 1 || tb.PolicyFiles[0].Target != tb.Executable {
		return fmt.Errorf("trusted builder requires exactly one fixed builder policy file")
	}
	if tb.PolicyFiles[0].Source != filepath.Join(tb.Root, "bin", "vrooli") {
		return fmt.Errorf("trusted builder policy source is not the provisioned builder binary")
	}
	if len(tb.PolicyHashes[tb.PolicyFiles[0].Source]) != 64 {
		return fmt.Errorf("trusted builder policy file requires a SHA-256 identity")
	}
	roles := map[string]bool{}
	for _, root := range tb.ToolchainRoots {
		if root.Name != "go" && root.Name != "node" {
			return fmt.Errorf("unsupported trusted builder toolchain role %q", root.Name)
		}
		if roles[root.Name] {
			return fmt.Errorf("duplicate trusted builder toolchain role %q", root.Name)
		}
		roles[root.Name] = true
		if !filepath.IsAbs(root.Source) || filepath.Clean(root.Source) != root.Source || root.Source == "/" {
			return fmt.Errorf("trusted builder toolchain source must be an absolute clean path")
		}
	}
	if !roles["go"] {
		return fmt.Errorf("trusted builder requires a pinned Go toolchain root")
	}
	for name := range tb.Env {
		if !safeEnvName(name) {
			return fmt.Errorf("trusted builder environment variable name is invalid")
		}
	}
	return nil
}

func validateWritablePaths(paths []string) error {
	for _, path := range paths {
		clean := filepath.Clean(filepath.FromSlash(strings.TrimSpace(path)))
		if clean == "." || clean == "" || !filepath.IsLocal(clean) || strings.ContainsAny(clean, "/\\") {
			return newError(CodeInvalidRequest, "writable build path must be a single workspace-relative directory", nil)
		}
	}
	return nil
}

func createWritablePaths(ctx context.Context, client *http.Client, base, sandboxID string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	for _, path := range paths {
		endpoint := strings.TrimRight(base, "/") + "/api/v1/sandboxes/" + sandboxID + "/files/content?path=" + url.QueryEscape(path)
		status, _, err := doRawJSON(ctx, client, http.MethodGet, endpoint, nil)
		if err != nil {
			return newPrerequisite("workspace-sandbox files API is unavailable: " + err.Error())
		}
		if status == http.StatusOK || status == http.StatusBadRequest {
			return newError(CodeBuildFailed, "build writable path already exists in the pinned source tree", nil)
		}
		if status != http.StatusNotFound {
			return newError(CodeBuildFailed, fmt.Sprintf("inspect isolated build staging path failed with HTTP %d", status), nil)
		}
		mkdirEndpoint := strings.TrimRight(base, "/") + "/api/v1/sandboxes/" + sandboxID + "/files/mkdir"
		status, _, err = doRawJSON(ctx, client, http.MethodPost, mkdirEndpoint, map[string]any{"path": path})
		if err != nil {
			return newPrerequisite("workspace-sandbox files API is unavailable: " + err.Error())
		}
		if status != http.StatusCreated && status != http.StatusOK {
			return newError(CodeBuildFailed, fmt.Sprintf("create isolated build staging directory failed with HTTP %d", status), nil)
		}
	}
	return nil
}

func fetchSandboxOutput(ctx context.Context, client *http.Client, base, sandboxID, name, dest string, limit int64) error {
	endpoint := strings.TrimRight(base, "/") + "/api/v1/sandboxes/" + sandboxID + "/files/download?path=" + url.QueryEscape(name)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return newError(CodeBuildFailed, "create isolated build output download failed", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return newPrerequisite("workspace-sandbox isolated build output is unavailable: " + err.Error())
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		if strings.Contains(endpoint, "/files/download") && limit <= maxEntryBytes {
			return os.ErrNotExist
		}
		return newError(CodeBuildFailed, "isolated build did not produce a required output file", nil)
	}
	if response.StatusCode != http.StatusOK {
		return newError(CodeBuildFailed, fmt.Sprintf("download isolated build output failed with HTTP %d", response.StatusCode), nil)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return newError(CodeBuildFailed, "create source build output directory failed", err)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return newError(CodeBuildFailed, "create source build output failed", err)
	}
	n, copyErr := io.Copy(out, io.LimitReader(response.Body, limit+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n <= 0 || n > limit {
		_ = os.Remove(dest)
		return newError(CodeBuildFailed, "isolated build output has an unsupported size or could not be copied", copyErr)
	}
	return nil
}

func validateOutputNames(names []string) ([]string, error) {
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		clean := filepath.Clean(filepath.FromSlash(name))
		if name == "" || !filepath.IsLocal(clean) || strings.HasPrefix(clean, "..") || filepath.Base(clean) == "." {
			return nil, newError(CodeInvalidRequest, "isolation output path is outside the workspace", nil)
		}
		out = append(out, filepath.ToSlash(clean))
	}
	return out, nil
}

func safeEnvName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i, r := range name {
		if (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func boundedText(value string) string {
	text := strings.Join(strings.Fields(value), " ")
	if len(text) > 512 {
		return text[:512]
	}
	return text
}

func missingToolOutput(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range []string{"not found", "no such file", "command not found", "is not installed", "not installed", "executable file not found"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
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

func doRawJSON(ctx context.Context, client *http.Client, method, endpoint string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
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
	if err != nil {
		if os.IsNotExist(err) {
			return newError(CodeBuildFailed, "isolated build did not produce a required output file", nil)
		}
		return newError(CodeBuildFailed, "inspect isolated build output failed", err)
	}
	if !info.Mode().IsRegular() {
		return newError(CodeBuildFailed, "isolated build output is not a regular file", nil)
	}
	if info.Size() <= 0 || info.Size() > limit {
		return newError(CodeBuildFailed, "isolated build output has an unsupported size", nil)
	}
	in, err := os.Open(source)
	if err != nil {
		return newError(CodeBuildFailed, "open isolated build output failed", err)
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return newError(CodeBuildFailed, "create source build output directory failed", err)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return newError(CodeBuildFailed, "create source build output failed", err)
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, limit+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n != info.Size() {
		_ = os.Remove(dest)
		return newError(CodeBuildFailed, "copy isolated build output failed", copyErr)
	}
	return nil
}
