package apppackage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/binaryfetch"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/config"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// Handoffs move only unsigned packages and a fresh request, never a build
// checkout, worker program, release key or executed command. The caller
// obtains the request and response digests independently via the trusted
// release job. A file received with its own asserted digest is not authority.
const (
	requestName     = "request.json"
	handoffVersion  = 1
	handoffLifetime = 24 * time.Hour
)

type workerIdentity struct {
	SchemaVersion int    `json:"schema_version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	WorkerSHA256  string `json:"worker_sha256"`
	CheckerSHA256 string `json:"checker_sha256"`
	HostBuild     uint32 `json:"host_build,omitempty"`
	SandboxSHA256 string `json:"sandbox_sha256,omitempty"`
}

type stageIdentity struct {
	App           string `json:"app"`
	EntrySHA256   string `json:"entry_sha256"`
	ArchiveSHA256 string `json:"archive_sha256"`
	TreeSHA256    string `json:"tree_sha256"`
	Bytes         int64  `json:"bytes"`
}

type workerRequest struct {
	entries       []component.Entry
	SchemaVersion int             `json:"schema_version"`
	Challenge     string          `json:"challenge"`
	Issued        time.Time       `json:"issued_at"`
	Worker        workerIdentity  `json:"worker"`
	Apps          []stageIdentity `json:"apps"`
}

type workerResult struct {
	SchemaVersion int                    `json:"schema_version"`
	RequestSHA256 string                 `json:"request_sha256"`
	Worker        workerIdentity         `json:"worker"`
	Checks        []component.StartCheck `json:"checks"`
}

func validHash(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (w workerIdentity) valid() bool {
	if w.SchemaVersion != handoffVersion || !validHash(w.WorkerSHA256) || !validHash(w.CheckerSHA256) {
		return false
	}
	switch w.OS {
	case "windows":
		return w.Arch == "amd64" && w.HostBuild >= 26100 && validHash(w.SandboxSHA256)
	case "linux":
		return (w.Arch == "amd64" || w.Arch == "arm64") && w.HostBuild == 0 && w.SandboxSHA256 == ""
	}
	return false
}

// DescribeDesktopWorker records the current worker identity and returns
// the digest for the release reviewer.
func DescribeDesktopWorker(ctx context.Context, cli, out string) (string, error) {
	w, err := identifyDesktopWorker(ctx, cli)
	if err != nil {
		return "", err
	}
	return saveCheckDocument(out, w)
}

// identifyDesktopWorker measures this checker and a pseudonymous machine
// identity. It does not run either an app or a sandbox.
func identifyDesktopWorker(ctx context.Context, cli string) (workerIdentity, error) {
	w := workerIdentity{SchemaVersion: handoffVersion, OS: runtime.GOOS, Arch: runtime.GOARCH}
	if err := w.inspectNative(ctx, cli); err != nil {
		return workerIdentity{}, err
	}
	machine := nodestate.MachineID()
	if machine == "" {
		return workerIdentity{}, errors.New("release worker identity is unavailable")
	}
	w.WorkerSHA256 = opaqueDigest("vrooli-app-check/worker/v1/" + machine)
	self, err := os.Executable()
	if err != nil {
		return workerIdentity{}, err
	}
	w.CheckerSHA256, err = binaryfetch.FileDigestContext(ctx, self)
	if err != nil {
		return workerIdentity{}, err
	}
	if !w.valid() {
		return workerIdentity{}, errors.New("unsupported desktop qualification worker")
	}
	return w, nil
}

func serialized(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	return append(data, '\n'), err
}

// saveCheckDocument writes a new worker identity or result without replacing
// any prior approval, evidence or stage.
func saveCheckDocument(path string, document any) (string, error) {
	raw, err := serialized(document)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return "", errors.New("use an absolute new evidence file")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, writeErr := file.Write(raw)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return "", err
	}
	return opaqueDigest(string(raw)), nil
}

func verifiedDocument(path, digest string, doc any) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("use an absolute evidence path")
	}
	if !validHash(digest) {
		return errors.New("a reviewed SHA-256 digest is required")
	}
	raw, err := readStageDocument(path, doc)
	if err != nil {
		return err
	}
	if opaqueDigest(string(raw)) != digest {
		return errors.New("the file differs from the independently reviewed digest")
	}
	canonical, err := serialized(doc)
	if err != nil || string(canonical) != string(raw) {
		return errors.New("noncanonical handoff document")
	}
	return nil
}

func stagedPackage(ctx context.Context, dir string, worker workerIdentity) (component.Entry, stageIdentity, []byte, error) {
	var e component.Entry
	var id stageIdentity
	if err := plainStage(dir); err != nil {
		return e, id, nil, err
	}
	if _, err := os.Lstat(filepath.Join(dir, "entry.signed.json")); !os.IsNotExist(err) {
		return e, id, nil, errors.New("use an unsigned stage before catalog assembly")
	}
	raw, err := readStageDocument(filepath.Join(dir, EntryFile), &e)
	if err != nil {
		return e, id, nil, err
	}
	if err := e.ValidateStagedApp(); err != nil {
		return e, id, nil, err
	}
	if e.OS != worker.OS || e.Arch != worker.Arch || e.Desktop == nil || e.Startup != nil || e.ArtifactURL != "" || e.StandaloneURL != "" {
		return e, id, nil, errors.New("an unsigned desktop stage matching the reviewed worker is required")
	}
	file := filepath.Join(dir, ArchiveFile)
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() != e.Size {
		return e, id, nil, errors.New("package contents or size changed")
	}
	digest, err := binaryfetch.FileDigestContext(ctx, file)
	if err != nil {
		return e, id, nil, err
	}
	if digest != e.SHA256 {
		return e, id, nil, errors.New("archive differs from its package description")
	}
	id = stageIdentity{App: e.ID, EntrySHA256: opaqueDigest(string(raw)), ArchiveSHA256: digest, TreeSHA256: e.TreeSHA256, Bytes: e.Size}
	return e, id, raw, nil
}

func plainStage(dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return errors.New("use an absolute stage or handoff directory")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("missing or redirected stage directory")
	}
	actual, err := filepath.EvalSymlinks(dir)
	if err != nil || actual != dir && !(runtime.GOOS == "windows" && strings.EqualFold(actual, dir)) {
		return errors.New("redirected stage directory")
	}
	return nil
}

func copyStage(ctx context.Context, source, dest string, w workerIdentity) (stageIdentity, error) {
	_, id, raw, err := stagedPackage(ctx, source, w)
	if err != nil {
		return id, err
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		return id, err
	}
	if err := os.WriteFile(filepath.Join(dest, EntryFile), raw, 0600); err != nil {
		return id, err
	}
	in, err := os.Open(filepath.Join(source, ArchiveFile))
	if err != nil {
		return id, err
	}
	defer in.Close()
	out, err := os.OpenFile(filepath.Join(dest, ArchiveFile), os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
	if err != nil {
		return id, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, id.Bytes+1))
	if err := errors.Join(copyErr, out.Sync(), out.Close()); err != nil {
		return id, err
	}
	if n != id.Bytes {
		return id, errors.New("archive changed during transfer")
	}
	_, after, _, err := stagedPackage(ctx, dest, w)
	if err != nil {
		return id, err
	}
	if after != id {
		return id, errors.New("stage changed during transfer")
	}
	return id, nil
}

func appDir(root string, index int) string {
	return filepath.Join(root, fmt.Sprintf("app-%02d", index+1))
}
func (r workerRequest) validate(now time.Time) error {
	if r.SchemaVersion != handoffVersion || !validHash(r.Challenge) || !r.Worker.valid() || len(r.Apps) == 0 || len(r.Apps) > 100 {
		return errors.New("invalid desktop qualification request")
	}
	if r.Issued.After(now) || !r.Issued.Add(handoffLifetime).After(now) {
		return errors.New("the qualification request is expired or the clocks disagree. Prepare a fresh request")
	}
	seen := map[string]bool{}
	for _, a := range r.Apps {
		if a.App == "" || seen[a.App] || !validHash(a.EntrySHA256) || !validHash(a.ArchiveSHA256) || !validHash(a.TreeSHA256) || a.Bytes < 1 || a.Bytes > component.MaxPackageBytes {
			return errors.New("duplicate or invalid app in request")
		}
		seen[a.App] = true
	}
	return nil
}

func pendingProof(id stageIdentity, request string) component.StartCheck {
	return component.StartCheck{SchemaVersion: 2, SHA256: id.ArchiveSHA256, Reason: "waiting for a native check of request " + request}
}

// PrepareDesktopHandoff fixes the exact unsigned entries, archives, target
// and worker in one reviewable, single-purpose directory.
func PrepareDesktopHandoff(ctx context.Context, stages []string, workerFile, workerHash, out string) (string, error) {
	if !filepath.IsAbs(out) || filepath.Clean(out) != out || !filepath.IsAbs(workerFile) {
		return "", errors.New("absolute worker identity and new output directory required")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return "", errors.New("choose a new handoff directory")
	}
	if err := plainStage(filepath.Dir(out)); err != nil {
		return "", err
	}
	var challenge [32]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return "", err
	}
	request := workerRequest{SchemaVersion: handoffVersion, Challenge: hex.EncodeToString(challenge[:]), Issued: time.Now().UTC().Truncate(time.Second)}
	if err := verifiedDocument(workerFile, workerHash, &request.Worker); err != nil {
		return "", err
	}
	if !request.Worker.valid() {
		return "", errors.New("invalid review worker identity")
	}
	unlock, err := lockStages(ctx, stages)
	if err != nil {
		return "", err
	}
	defer unlock()
	scratch, err := os.MkdirTemp(filepath.Dir(out), ".qualification-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(scratch)
	for i, source := range stages {
		id, err := copyStage(ctx, source, appDir(scratch, i), request.Worker)
		if err != nil {
			return "", fmt.Errorf("stage %d: %w", i+1, err)
		}
		request.Apps = append(request.Apps, id)
	}
	if err := request.validate(time.Now()); err != nil {
		return "", err
	}
	digest, err := saveCheckDocument(filepath.Join(scratch, requestName), request)
	if err != nil {
		return "", err
	}
	// A new review supersedes prior positive checks, even if transfer is
	// interrupted. A returned check can only resume this exact request.
	for i, path := range stages {
		if err := (StartRequest{Stage: path}).record(pendingProof(request.Apps[i], digest)); err != nil {
			return "", err
		}
	}
	if err := config.PublishOwnedDirectory(scratch, out); err != nil {
		return "", err
	}
	return digest, nil
}

func onlyNames(dir string, names ...string) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) != len(names) {
		return errors.New("unexpected handoff contents")
	}
	slices.Sort(names)
	for i, file := range files {
		if file.Name() != names[i] || file.Type()&os.ModeSymlink != 0 {
			return errors.New("unexpected or redirected handoff member")
		}
	}
	return nil
}

func openRequest(ctx context.Context, root, digest string) (workerRequest, error) {
	var r workerRequest
	if err := plainStage(root); err != nil {
		return r, err
	}
	if err := verifiedDocument(filepath.Join(root, requestName), digest, &r); err != nil {
		return r, err
	}
	if err := r.validate(time.Now()); err != nil {
		return r, err
	}
	names := []string{requestName}
	for i := range r.Apps {
		path := appDir(root, i)
		if err := plainStage(path); err != nil {
			return r, err
		}
		if err := onlyNames(path, EntryFile, ArchiveFile); err != nil {
			return r, err
		}
		e, id, _, err := stagedPackage(ctx, path, r.Worker)
		if err != nil {
			return r, err
		}
		if id != r.Apps[i] {
			return r, errors.New("transferred package differs from reviewed inputs")
		}
		r.entries = append(r.entries, e)
		names = append(names, filepath.Base(path))
	}
	return r, onlyNames(root, names...)
}

func (r workerRequest) checkResult(i int, c component.StartCheck) error {
	app := r.Apps[i]
	e := r.entries[i]
	e.Startup = &c
	if !e.HasDesktopProof() || c.CheckedAt.Before(r.Issued) || c.CheckedAt.After(time.Now()) || !c.CheckedAt.Before(r.Issued.Add(handoffLifetime)) {
		return fmt.Errorf("%s needs fresh isolated startup evidence for this request", app.App)
	}
	if r.Worker.OS == "windows" && (c.Windows.HostBuild != r.Worker.HostBuild || c.Windows.CheckerSHA256 != r.Worker.CheckerSHA256 || c.Windows.SandboxSHA256 != r.Worker.SandboxSHA256) {
		return errors.New("the Windows build, checker or approved sandbox changed")
	}
	return nil
}

// RunDesktopHandoff executes only after every input matches, in a fresh
// scratch directory. No writes to the received media are needed.
func RunDesktopHandoff(ctx context.Context, root, digest, cli, out string) (string, error) {
	r, err := openRequest(ctx, root, digest)
	if err != nil {
		return "", err
	}
	here, err := identifyDesktopWorker(ctx, cli)
	if err != nil {
		return "", err
	}
	if here != r.Worker {
		return "", errors.New("use the exact approved release worker, operating system and checker")
	}
	if !filepath.IsAbs(out) || filepath.Clean(out) != out {
		return "", errors.New("use an absolute new result file")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return "", errors.New("select a new result file")
	}
	if err := plainStage(filepath.Dir(out)); err != nil {
		return "", err
	}
	if relative, err := filepath.Rel(root, out); err == nil && filepath.IsLocal(relative) {
		return "", errors.New("write the result outside the handoff")
	}
	scratch, err := os.MkdirTemp("", "app-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(scratch)
	for i, expected := range r.Apps {
		got, err := copyStage(ctx, appDir(root, i), appDir(scratch, i), here)
		if err != nil {
			return "", err
		}
		if got != expected {
			return "", errors.New("the transferred stage differs from the approved app")
		}
	}
	result := workerResult{SchemaVersion: handoffVersion, RequestSHA256: digest, Worker: here}
	for i, app := range r.Apps {
		child, cancel := context.WithTimeout(ctx, 5*time.Minute)
		check, err := CheckDesktopStage(child, appDir(scratch, i), cli)
		cancel()
		if err != nil {
			return "", fmt.Errorf("checking %s: %w", app.App, err)
		}
		if !check.Started {
			return "", fmt.Errorf("%s did not start: %s", app.App, check.Reason)
		}
		if err := r.checkResult(i, check); err != nil {
			return "", err
		}
		result.Checks = append(result.Checks, check)
	}
	return saveCheckDocument(out, result)
}

// validateDesktopAcceptance rechecks both receipts and the original release
// stages while holding their locks. When accepted is false, a stage awaiting
// this request or already holding the result proof is accepted, so a partial
// write can resume. When accepted is true, only an already written result proof
// is accepted and no stage is written.
func validateDesktopAcceptance(ctx context.Context, root, digest, resultPath, resultDigest string, stages []string, accepted bool) (workerRequest, workerResult, func(), error) {
	var zeroRequest workerRequest
	var zeroResult workerResult
	unlock := func() {}
	r, err := openRequest(ctx, root, digest)
	if err != nil {
		return zeroRequest, zeroResult, unlock, err
	}
	var result workerResult
	if err := verifiedDocument(resultPath, resultDigest, &result); err != nil {
		return zeroRequest, zeroResult, unlock, err
	}
	if result.SchemaVersion != handoffVersion || result.RequestSHA256 != digest || result.Worker != r.Worker || len(result.Checks) != len(r.Apps) || len(stages) != len(r.Apps) {
		return zeroRequest, zeroResult, unlock, errors.New("the reviewed request, worker and returned proof must describe the same complete group of apps")
	}
	unlock, err = lockStages(ctx, stages)
	if err != nil {
		return zeroRequest, zeroResult, func() {}, err
	}
	if err := r.validate(time.Now()); err != nil {
		unlock()
		return zeroRequest, zeroResult, func() {}, err
	}
	for i, dir := range stages {
		_, got, _, err := stagedPackage(ctx, dir, r.Worker)
		if err != nil {
			unlock()
			return zeroRequest, zeroResult, func() {}, err
		}
		if got != r.Apps[i] {
			unlock()
			return zeroRequest, zeroResult, func() {}, errors.New("original stages changed or were supplied in a different order")
		}
		if err := r.checkResult(i, result.Checks[i]); err != nil {
			unlock()
			return zeroRequest, zeroResult, func() {}, err
		}
		var existing component.StartCheck
		if err := readStageJSON(filepath.Join(dir, component.StartCheckFile), &existing); err != nil {
			unlock()
			return zeroRequest, zeroResult, func() {}, err
		}
		if accepted {
			if existing != result.Checks[i] {
				unlock()
				return zeroRequest, zeroResult, func() {}, errors.New("this stage does not hold the accepted startup evidence for this result")
			}
			if err := component.RequireStarted(dir, r.entries[i]); err != nil {
				unlock()
				return zeroRequest, zeroResult, func() {}, err
			}
		} else if existing != pendingProof(got, digest) && existing != result.Checks[i] {
			unlock()
			return zeroRequest, zeroResult, func() {}, errors.New("this stage is awaiting a different qualification")
		}
	}
	return r, result, unlock, nil
}

// VerifyDesktopHandoffAcceptance performs the acceptance checks without
// writing to any stage. It succeeds only when every stage already holds the
// exact fresh startup evidence from this reviewed request and result.
func VerifyDesktopHandoffAcceptance(ctx context.Context, root, digest, resultPath, resultDigest string, stages []string) error {
	_, _, unlock, err := validateDesktopAcceptance(ctx, root, digest, resultPath, resultDigest, stages, true)
	if err != nil {
		return err
	}
	unlock()
	return nil
}

// AcceptDesktopHandoff rechecks both receipts and the original release
// stages before resuming the normal WithStartProof path. A partial write can
// resume with the same request and result only.
func AcceptDesktopHandoff(ctx context.Context, root, digest, resultPath, resultDigest string, stages []string) error {
	r, result, unlock, err := validateDesktopAcceptance(ctx, root, digest, resultPath, resultDigest, stages, false)
	if err != nil {
		return err
	}
	defer unlock()
	for i, dir := range stages {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := (StartRequest{Stage: dir}).record(result.Checks[i]); err != nil {
			return err
		}
		if err := component.RequireStarted(dir, r.entries[i]); err != nil {
			return err
		}
	}
	return nil
}

// A stage is the complete serialization domain for its public startup
// receipt. Keep the lock beside it so a standalone worker does not depend
// on a repository contract or create an installed Vrooli home.
func lockStages(ctx context.Context, stages []string) (func(), error) {
	if len(stages) == 0 || len(stages) > 100 {
		return nil, errors.New("provide one to 100 unsigned app stages")
	}
	keys := make(map[string]string, len(stages))
	var ordered []string
	var dirs []os.FileInfo
	for _, dir := range stages {
		if err := plainStage(dir); err != nil {
			return nil, err
		}
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		for _, prior := range dirs {
			if os.SameFile(prior, info) {
				return nil, errors.New("the same stage was supplied twice")
			}
		}
		dirs = append(dirs, info)
		key := dir
		if runtime.GOOS == "windows" {
			key = strings.ToLower(dir)
		}
		if _, ok := keys[key]; ok {
			return nil, errors.New("stage names differ only by case")
		}
		ordered = append(ordered, key)
		keys[key] = dir
	}
	slices.Sort(ordered)
	var held []func()
	unlock := func() {
		for i := len(held) - 1; i >= 0; i-- {
			held[i]()
		}
	}
	for _, key := range ordered {
		release, err := platform.AcquireFileLockContext(ctx, filepath.Join(keys[key], ".started.lock"))
		if err != nil {
			unlock()
			return nil, err
		}
		held = append(held, release)
	}
	return unlock, nil
}
