package verification

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/probes"
)

//go:embed worker.cjs
var workerScript string

// Run as one CommonJS program. The sandbox needs no checkout or module lookup.
var program = probes.Axe + "\n" + workerScript

type worker struct {
	paths  assets.Paths
	reason string
}

// Retained releases must be independent of the working tree, HOME and the
// browser cache. Never fall back to developer assets when validation fails.
func newWorker(env environment.Reader) worker {
	if environment.Value(env, "VROOLI_RUNTIME_RELEASE_ID") != "" {
		exe, err := os.Executable()
		if err != nil {
			return worker{reason: "worker_assets_unavailable"}
		}
		return packagedWorker(filepath.Dir(filepath.Dir(exe)), environment.Value(env, "VROOLI_VARIANT"))
	}
	if environment.Value(env, "VROOLI_DESKTOP_MODE") == "true" {
		// Electron packages have their own release descriptor and mode policy.
		// Resolve only its exact runtime, never a sibling or development cache.
		dir := environment.Value(env, "PLAYWRIGHT_BROWSERS_PATH")
		if !filepath.IsAbs(dir) {
			return worker{reason: "worker_assets_unavailable"}
		}
		launch, err := assets.DesktopLaunch(filepath.Dir(dir))
		if err != nil || launch.Root != dir {
			return worker{reason: "worker_assets_unavailable"}
		}
		return worker{paths: assets.Packaged(dir)}
	}
	dir, err := assets.CacheRoot()
	if err != nil {
		return worker{reason: "worker_assets_unavailable"}
	}
	return verifiedWorker(dir)
}

func packagedWorker(root, variant string) worker {
	dir, err := assets.VariantRoot(root, variant)
	if err != nil {
		return worker{reason: "worker_assets_unavailable"}
	}
	return verifiedWorker(dir)
}

// The native Node binary, driver, browser and probes must all belong to
// the same pinned runtime. No sidecar interpreter or host shim is used.
func verifiedWorker(dir string) worker {
	paths, err := assets.Verify(dir)
	if err != nil {
		return worker{reason: "worker_assets_unavailable"}
	}
	return worker{paths: paths}
}

// This is a cheap provisioning check, not a browser launch or a reservation.
func (w worker) provisioned() bool {
	if w.reason != "" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || !filepath.IsAbs(w.paths.Core) {
		return false
	}
	for _, path := range []string{"/usr/bin/bwrap", "/usr/bin/prlimit", w.paths.Node, filepath.Join(w.paths.Shell, assets.Executable)} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			return false
		}
	}
	for _, path := range []string{filepath.Join(w.paths.Core, "package.json"), w.paths.Axe, w.paths.Geometry} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

// Only the installed driver core, its matching browser, and the two analysis
// probes are visible. No workspace, profiles, sockets or host network. Missing
// isolation or dependencies are provisioning failures, never a fallback to
// launching on the host.
func (w worker) command(ctx context.Context) (*exec.Cmd, string) {
	if w.reason != "" {
		return nil, w.reason
	}
	if !w.provisioned() {
		return nil, "worker_unavailable"
	}
	args := []string{
		"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session",
		"--cap-drop", "ALL", "--seccomp", "3",
		"--ro-bind", w.paths.Node, "/usr/bin/node", "--ro-bind", "/usr/bin/prlimit", "/usr/bin/prlimit",
		"--ro-bind", "/usr/lib", "/usr/lib", "--ro-bind-try", "/usr/lib64", "/usr/lib64",
		"--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", "/etc/fonts", "/etc/fonts", "--ro-bind", "/usr/share/fonts", "/usr/share/fonts",
		"--ro-bind-try", "/usr/share/fontconfig", "/usr/share/fontconfig",
		"--ro-bind", w.paths.Core, "/playwright",
		"--ro-bind", w.paths.Shell, "/browser",
		"--ro-bind", w.paths.Axe, "/axe.js",
		"--ro-bind", w.paths.Geometry, "/geometry.js",
		"--proc", "/proc", "--dev", "/dev", "--size", "134217728", "--tmpfs", "/tmp", "--remount-ro", "/", "--chdir", "/tmp",
		"--clearenv", "--setenv", "PATH", "/usr/bin", "--setenv", "HOME", "/tmp",
		"/usr/bin/prlimit", "--cpu=35", "--nofile=512", "--fsize=33554432", "--",
		"/usr/bin/node", "--no-global-search-paths", "--max-old-space-size=192", "-e", program,
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.WaitDelay = 2 * time.Second
	return cmd, ""
}

type observation struct {
	Browser string            `json:"browser"`
	Checks  []contract.Check  `json:"checks"`
	Images  map[string][]byte `json:"images"`
	Reason  string            `json:"reason"`
}

type source func(context.Context, contract.Input) (*broker, error)

func (w worker) execute(ctx context.Context, in contract.Input, r *contract.Report, connect source) map[string][]byte {
	// One deadline covers the sandbox, Chromium's actual startup handshake
	// and every observation. An earlier claim or shutdown deadline still wins.
	ctx, cancel := context.WithTimeout(ctx, contract.MaxExecution)
	defer cancel()
	r.Status = contract.Unavailable
	cmd, reason := w.command(ctx)
	if reason != "" {
		r.Reason = reason
		return nil
	}
	b, err := connect(ctx, in)
	if err != nil {
		r.Reason = "website_unreachable"
		if errors.Is(err, contract.ErrPrivate) {
			r.Reason = "target_not_public"
		}
		return nil
	}
	if b.client != nil {
		defer b.client.CloseIdleConnections()
	}
	filter, err := browserFilter()
	if err != nil {
		r.Reason = "worker_unavailable"
		return nil
	}
	defer filter.Close()
	cmd.ExtraFiles = []*os.File{filter}
	input, err := cmd.StdinPipe()
	if err != nil {
		r.Reason = "worker_unavailable"
		return nil
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		r.Reason = "worker_unavailable"
		return nil
	}
	send := json.NewEncoder(input)
	// One small, closed message format in each direction. No subprocess output
	// or remote console content enters logs, errors, or the report.
	err = send.Encode(struct {
		contract.Input
		Views  []contract.Viewport `json:"views"`
		Target string              `json:"target"`
	}{in, in.Viewports(), b.target.String()})
	lines := bufio.NewScanner(output)
	lines.Buffer(nil, 3<<20)
	var result *observation
	var replies exchange
	var group sync.WaitGroup
	parallel := make(chan struct{}, 6)
	for err == nil && lines.Scan() {
		var msg struct {
			Fetch  *fetch       `json:"fetch"`
			Result *observation `json:"result"`
		}
		if json.Unmarshal(lines.Bytes(), &msg) != nil || result != nil || (msg.Result == nil) == (msg.Fetch == nil) {
			r.Reason = "worker_protocol_error"
			break
		}
		if msg.Result != nil {
			result = msg.Result
			continue
		}
		if r.Requests >= maxRequests {
			r.Reason = "request_limit"
			break
		}
		r.Requests++
		q := *msg.Fetch
		parallel <- struct{}{}
		group.Go(func() {
			defer func() { <-parallel }()
			answer := b.get(ctx, q)
			answer.ID = q.ID
			if !replies.send(answer, send.Encode) {
				cancel()
			}
		})
	}
	if result == nil || lines.Err() != nil || r.Reason != "" {
		cancel()
	}
	group.Wait()
	err = cmd.Wait()
	r.ResponseBytes = replies.bytes
	switch {
	case r.Reason != "":
		return nil
	case replies.failure != "":
		r.Reason = replies.failure
	case err != nil || result == nil:
		r.Reason = "worker_unavailable"
	case result.Reason != "":
		switch result.Reason {
		case "navigation_unavailable", "observation_unavailable", "interaction_blocked", "capture_unavailable", "browser_unavailable", "request_blocked":
			r.Reason = result.Reason
		default:
			r.Reason = "worker_unavailable"
		}
	case result.complete(in, r):
		return result.Images
	default:
		r.Reason = "incomplete_evidence"
	}
	return nil
}

// Reject missing or duplicate observations and malformed screenshots. Recompute
// the disposition from the contract so a partial run cannot be sold as passed.
func (o observation) complete(in contract.Input, r *contract.Report) bool {
	views := in.Viewports()
	if o.Browser != "Chromium "+assets.BrowserVersion || len(o.Images) != len(views) {
		return false
	}
	candidate := *r
	candidate.Status, candidate.Browser, candidate.Checks = contract.Passed, o.Browser, o.Checks
	for _, c := range o.Checks {
		if c.Detail == "" || len(c.Detail) > 768 {
			return false
		}
		if c.Status == contract.Failed {
			candidate.Status, candidate.Reason = contract.Failed, "product_defect"
		}
	}
	for _, v := range views {
		img := o.Images[v.Name]
		e := contract.Evidence{
			Viewport: v.Name, Path: contract.Path + "/" + r.ID + "/evidence/" + v.Name,
			SHA256: contract.Digest(img), Bytes: len(img), MediaType: "image/jpeg", Width: v.Width, Height: v.Height,
		}
		if !e.ValidJPEG(img) {
			return false
		}
		candidate.Evidence = append(candidate.Evidence, e)
	}
	if !candidate.ValidFor(in, r.Key) {
		return false
	}
	*r = candidate
	return true
}
