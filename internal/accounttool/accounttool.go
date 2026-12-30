package accounttool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	_ "github.com/vrooli/vrooli/internal/artifactcodecs" // register the bounded tar.xz decoder
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/tools"
)

// Plan is the path-free review of one optional account tool operation.
type Plan struct {
	Name, Version, Action, SHA256, ReviewSHA256, Reason string
	DownloadBytes, InstalledBytes, RequiredBytes        uint64
}

var errStaleReview = errors.New("accounttool: review is stale or does not match this choice")

const (
	actionInstall = "install"
	actionKeep    = "keep"
	actionBlocked = "blocked"

	reasonUnsupported = "unsupported"
	reasonOccupied    = "occupied"
	reasonSpace       = "space"
	reasonUnavailable = "unavailable"
	reasonChanged     = "changed"
)

var lockUnsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// engine is the unexported per-instance seam. Production uses defaultEngine;
// package-local tests and a Go overlay may construct an engine with the same
// embedded manifests, a fetch seam for cached offline inputs, a free-space
// seam and a lock seam without touching live user files or the network.
type engine struct {
	os, arch  string
	manifests fs.FS
	fetch     func(context.Context, binaryfetch.Target, string) error
	freeSpace func(string) (int64, error)
	lock      func(context.Context, string, string) (func(), error) // home, key
	record    func(string, ...cliinstall.InstallEntry) error
	failpoint func(point string) error
}

func defaultEngine() *engine {
	return &engine{
		os:        runtime.GOOS,
		arch:      runtime.GOARCH,
		manifests: tools.Manifests,
		fetch: func(ctx context.Context, target binaryfetch.Target, destination string) error {
			return binaryfetch.DownloadExact(ctx, target, destination, target.DownloadBytes)
		},
		freeSpace: retention.FreeSpace,
		lock:      acquireToolLock,
		record:    cliinstall.RecordToolArtifacts,
	}
}

// Supported reports whether this build's OS/architecture has an eligible
// embedded full-profile URL pin with exact digest and declared budgets. It
// reads no host files and makes no network requests.
func Supported(name string) bool { return supported(name) }

// Review reports what an optional install would do, or what is already kept.
// It is read-only: it never creates files, runs commands, downloads input or
// adopts an unowned file.
func Review(ctx context.Context, home, name string) (Plan, error) {
	return defaultEngine().review(ctx, home, name)
}

// Apply reacquires the tool lock, recovers its own interrupted transaction,
// rechecks the review digest and applies an exact non-clobbering install. It
// returns a fresh verified "keep" plan on success. A stale or wrong choice is
// rejected with an error.
func Apply(ctx context.Context, home, name, reviewSHA256 string) (Plan, error) {
	return defaultEngine().apply(ctx, home, name, reviewSHA256)
}

func acquireToolLock(ctx context.Context, home, key string) (func(), error) {
	pathFn := func(k string) (string, error) {
		stateRoot, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
		if err != nil {
			return "", err
		}
		return filepath.Join(stateRoot, "locks", "artifact-"+lockUnsafeName.ReplaceAllString(strings.TrimSpace(k), "-")+".lock"), nil
	}
	return artifactlock.AcquireWithPathContext(ctx, key, pathFn)
}

func normalizeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func canonicalHome(home string) (string, error) {
	if strings.TrimSpace(home) == "" || strings.ContainsRune(home, 0) {
		return "", errors.New("accounttool: home is required")
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("accounttool: home must be absolute")
	}
	return filepath.Clean(home), nil
}

func (e *engine) review(ctx context.Context, home, name string) (Plan, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	canonical, err := canonicalHome(home)
	if err != nil {
		return Plan{}, err
	}
	info, ok := e.resolve(name)
	if !ok {
		planName := ""
		if safeToolName(name) {
			planName = name
		}
		return e.finishPlan(nil, canonical, Plan{Name: planName, Action: actionBlocked, Reason: reasonUnsupported})
	}
	resolved, err := e.withPaths(info, canonical)
	if err != nil {
		return e.finishPlan(&info, canonical, Plan{Name: info.name, Version: info.version, SHA256: info.sha256, Action: actionBlocked, Reason: reasonUnsupported})
	}
	return e.reviewResolved(ctx, canonical, resolved)
}

func (e *engine) reviewResolved(ctx context.Context, home string, info manifestInfo) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	plan := Plan{
		Name: info.name, Version: info.version, SHA256: info.sha256,
		DownloadBytes: info.downloadBytes, InstalledBytes: info.installedBytes, RequiredBytes: info.requiredBytes,
	}
	homeInfo, err := os.Stat(home)
	if err != nil {
		if os.IsNotExist(err) {
			plan.Action, plan.Reason = actionBlocked, reasonUnavailable
			return e.finishPlan(&info, home, plan)
		}
		return Plan{}, errors.New("accounttool: home cannot be inspected")
	}
	if !homeInfo.IsDir() {
		plan.Action, plan.Reason = actionBlocked, reasonUnavailable
		return e.finishPlan(&info, home, plan)
	}
	if homeLstat, err := os.Lstat(home); err != nil || homeLstat.Mode()&os.ModeSymlink != 0 {
		plan.Action, plan.Reason = actionBlocked, reasonOccupied
		return e.finishPlan(&info, home, plan)
	}
	state, _ := e.classify(ctx, home, info)
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	switch state {
	case stateAbsent:
		plan.Action = actionInstall
		if e.freeSpace == nil {
			e.freeSpace = retention.FreeSpace
		}
		free, err := e.freeSpace(info.root)
		if err != nil || free < 0 {
			plan.Action, plan.Reason = actionBlocked, reasonUnavailable
		} else if uint64(free) < info.requiredBytes {
			plan.Action, plan.Reason = actionBlocked, reasonSpace
		}
	case stateVerified:
		plan.Action = actionKeep
		plan.DownloadBytes = 0
		plan.RequiredBytes = 0
	case stateOccupied:
		plan.Action, plan.Reason = actionBlocked, reasonOccupied
	case stateChanged:
		plan.Action, plan.Reason = actionBlocked, reasonChanged
	default:
		plan.Action, plan.Reason = actionBlocked, reasonUnavailable
	}
	return e.finishPlan(&info, home, plan)
}

func (e *engine) finishPlan(info *manifestInfo, home string, plan Plan) (Plan, error) {
	plan.ReviewSHA256 = reviewDigest(info, home, plan)
	return plan, nil
}

func reviewDigest(info *manifestInfo, home string, plan Plan) string {
	var b strings.Builder
	write := func(fields ...string) {
		for _, field := range fields {
			fmt.Fprintf(&b, "%d:%s\n", len(field), field)
		}
	}
	write("accounttool-review-v1", plan.Name, plan.Version, plan.Action, plan.Reason, plan.SHA256)
	write("account", home)
	write("costs", fmt.Sprint(plan.DownloadBytes), fmt.Sprint(plan.InstalledBytes), fmt.Sprint(plan.RequiredBytes))
	state := "unsupported"
	switch plan.Action {
	case actionInstall:
		state = "absent"
	case actionKeep:
		state = "verified"
	case actionBlocked:
		state = plan.Reason
	}
	write("installed", state)
	if info != nil {
		keys := make([]string, 0, len(info.runtimeEnv))
		for key := range info.runtimeEnv {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		write("target", info.name, info.version, info.os, info.arch, info.layout, info.url, info.sha256,
			info.archive, info.binPath, info.mode, info.command,
			fmt.Sprint(info.downloadBytes), fmt.Sprint(info.maxExpanded), fmt.Sprint(info.maxEntries),
			fmt.Sprint(info.installedBytes), fmt.Sprint(info.requiredBytes))
		for _, key := range keys {
			write("env", key, info.runtimeEnv[key])
		}
		write("manifest", info.manifestSHA256, info.targetSHA256)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func (e *engine) apply(ctx context.Context, home, name, reviewSHA256 string) (Plan, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	canonical, err := canonicalHome(home)
	if err != nil {
		return Plan{}, err
	}
	approved := strings.ToLower(strings.TrimSpace(reviewSHA256))
	if len(approved) != 64 {
		return Plan{}, errStaleReview
	}
	if _, err := hex.DecodeString(approved); err != nil {
		return Plan{}, errStaleReview
	}
	info, ok := e.resolve(name)
	if !ok {
		current, err := e.review(ctx, canonical, name)
		if err != nil {
			return Plan{}, err
		}
		if !strings.EqualFold(current.ReviewSHA256, approved) {
			return Plan{}, errStaleReview
		}
		return current, nil
	}
	if e.lock == nil {
		e.lock = acquireToolLock
	}
	unlock, err := e.lock(ctx, canonical, info.name)
	if err != nil {
		return Plan{}, err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if err := e.recover(ctx, canonical, info.name); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Plan{}, ctxErr
		}
		return Plan{}, err
	}
	resolved, err := e.withPaths(info, canonical)
	if err != nil {
		blocked, finishErr := e.finishPlan(&info, canonical, Plan{Name: info.name, Version: info.version, SHA256: info.sha256, Action: actionBlocked, Reason: reasonUnsupported})
		if finishErr != nil {
			return Plan{}, finishErr
		}
		if !strings.EqualFold(blocked.ReviewSHA256, approved) {
			return Plan{}, errStaleReview
		}
		return blocked, nil
	}
	current, err := e.reviewResolved(ctx, canonical, resolved)
	if err != nil {
		return Plan{}, err
	}
	if !strings.EqualFold(current.ReviewSHA256, approved) {
		return Plan{}, errStaleReview
	}
	if current.Action != actionInstall {
		return current, nil
	}
	return e.install(ctx, canonical, resolved)
}

func (e *engine) checkFailpoint(point string) error {
	if e.failpoint == nil {
		return nil
	}
	return e.failpoint(point)
}
