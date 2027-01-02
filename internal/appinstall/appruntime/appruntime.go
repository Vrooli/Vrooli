// Package appruntime lets the installer start and stop apps through the
// control plane's own lifecycle.
package appruntime

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strconv"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/buildadmission"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/nodejsruntime"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// Runner is the part of the lifecycle that the installer needs.
type Runner interface {
	StartContext(ctx context.Context, name string, opts lifecycle.StartOptions) (lifecycle.Result, error)
	StopContext(ctx context.Context, name string, opts lifecycle.StopOptions) error
	SelectedRuntimeReleaseID(ctx context.Context, name string) (string, error)
}

type runtime struct {
	root, home string
	runner     Runner
}

// New connects the installer to runner.
func New(root, home string, runner Runner) appinstall.Runtime {
	return runtime{root: root, home: home, runner: runner}
}

// Running asks the registry, not the app's files: a release that is only being
// tried runs under the app's name before the app is known by it.
func (r runtime) Running(ctx context.Context, app string) (bool, error) {
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: r.home})
	if err != nil {
		return false, err
	}
	defer store.Close()
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{Scenario: app, Variant: scenarioruntime.DefaultVariant, Statuses: scenarioruntime.ActiveInstanceStatuses()})
	return len(instances) > 0, err
}

// Start returns when the app has answered its health check with the identity of
// exactly the release that was started.
func (r runtime) Start(ctx context.Context, app, path string) error {
	served := r.watch(ctx, app)
	_, err := r.runner.StartContext(ctx, app, lifecycle.StartOptions{CustomPath: path})
	if mayHave := served(); err != nil && !mayHave {
		return &appinstall.SilentError{Err: err}
	}
	return err
}

const (
	lookEvery = 200 * time.Millisecond
	lookFor   = time.Second
)

// watch looks, while an app starts, whether it takes requests on one of its
// ports. The answer says whether it may have at any moment: a look that failed
// counts as yes, because then nobody knows.
func (r runtime) watch(ctx context.Context, app string) (served func() bool) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	// Before the app starts: two programs that make a new registry at the same
	// moment are in each other's way.
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: r.home})
	if err != nil {
		cancel()
		return func() bool { return true }
	}
	started, found := make(chan struct{}), make(chan bool, 1)
	go func() {
		defer store.Close()
		every := time.NewTicker(lookEvery)
		defer every.Stop()
		for last := false; ; {
			if takes, err := takesRequests(ctx, store, app); takes || err != nil || last {
				found <- takes || err != nil
				return
			}
			select {
			case <-every.C:
			case <-started:
				last = true
			}
		}
	}()
	return func() bool {
		defer cancel()
		close(started)
		return <-found
	}
}

func takesRequests(ctx context.Context, store *scenarioruntime.SQLiteStore, app string) (bool, error) {
	claims, err := store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{Scenario: app, Variant: scenarioruntime.DefaultVariant, Statuses: scenarioruntime.ActivePortClaimStatuses()})
	if err != nil {
		return false, err
	}
	dialer := net.Dialer{Timeout: lookFor}
	for _, claim := range claims {
		// A local port can serve on either IP family. Missing an IPv6-only
		// listener could discard work entered while a release was starting.
		hosts := []string{claim.BindHost}
		if ip := net.ParseIP(claim.BindHost); claim.BindHost == "" || claim.BindHost == "localhost" || ip.IsLoopback() || ip.IsUnspecified() {
			hosts = []string{"127.0.0.1", "::1"}
		}
		for _, host := range hosts {
			if connection, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(claim.Port))); err == nil {
				return true, connection.Close()
			}
		}
	}
	return false, nil
}

func (r runtime) Stop(ctx context.Context, app string) error {
	return r.runner.StopContext(ctx, app, lifecycle.StopOptions{})
}

func (r runtime) Missing(ctx context.Context, manifest []byte) ([]appinstall.Need, error) {
	app, done, err := r.packaged(manifest)
	if err != nil {
		return nil, err
	}
	defer done()
	var needs []appinstall.Need
	node, err := lifecycle.NodeVersion(app)
	if err != nil {
		return nil, err
	}
	if manager := (nodejsruntime.RuntimeManager{Home: r.home}); node != "" && !manager.Has(ctx, node) {
		bytes, err := manager.DownloadBytes(node)
		if err != nil {
			return nil, err
		}
		needs = append(needs, appinstall.Need{Name: "Node", For: "which shows the app's screens", Bytes: uint64(bytes), Brought: true, Required: true})
	}
	declared, err := r.declared(app, node != "")
	if err != nil || len(declared.Tools) == 0 {
		return needs, err
	}
	declared, err = r.applyPortableMedia(ctx, app, declared)
	if err != nil {
		return nil, err
	}
	report, err := vrooliruntime.InspectRequirements("", declared)
	if err != nil {
		return nil, err
	}
	for _, tool := range report.Tools {
		if !slices.Contains(report.MissingRequired, tool.Name) && !slices.Contains(report.MissingOptional, tool.Name) {
			continue
		}
		need := appinstall.Need{Name: tool.Name, For: "which it needs to work", Required: tool.Required}
		for _, known := range declared.Tools {
			// Only what is a download into Vrooli's own folder. The system's
			// packages want an administrator, and that is a person's decision.
			if known.Name == tool.Name && tool.InstallSupported {
				need.Bytes, need.Brought = download(known)
				break
			}
		}
		needs = append(needs, need)
	}
	return needs, nil
}

// download excludes system packages and tools requiring a person's action.
func download(tool hostreqspec.ResolvedRequirement) (uint64, bool) {
	if tool.Manual || tool.Acquisition == nil || tool.Acquisition.Kind != "url" {
		return 0, false
	}
	target, ok := hostreqkit.TargetFor(tool.Acquisition, goruntime.GOOS, goruntime.GOARCH)
	if !ok || target.URL == "" || target.SHA256 == "" || target.DownloadBytes < 0 {
		return 0, false
	}
	return uint64(target.DownloadBytes), true
}

func (r runtime) Provide(ctx context.Context, manifest []byte, downloads []appinstall.Need) error {
	app, done, err := r.packaged(manifest)
	if err != nil {
		return err
	}
	defer done()
	node, err := lifecycle.NodeVersion(app)
	if err != nil {
		return err
	}
	declared, err := r.declared(app, node != "")
	if err != nil {
		return err
	}
	// Never pass a system package or an optional tool to automatic setup.
	// Availability can change while the app itself is being downloaded.
	var selected hostreq.Resolution
	var getNode bool
	for _, need := range downloads {
		if !need.Required || !need.Brought {
			return appinstall.ErrPlanChanged
		}
		if node != "" && need.Name == "Node" {
			getNode = true
			continue
		}
		index := slices.IndexFunc(declared.Tools, func(tool hostreqspec.ResolvedRequirement) bool {
			size, ok := download(tool)
			return ok && tool.Required && tool.Name == need.Name && size == need.Bytes
		})
		if index == -1 {
			return appinstall.ErrPlanChanged
		}
		selected.Tools = append(selected.Tools, declared.Tools[index])
	}
	if getNode {
		if _, err := lifecycle.EnsureNode(ctx, r.home, app); err != nil {
			return err
		}
	}
	if len(selected.Tools) == 0 {
		return nil
	}
	_, err = vrooliruntime.EnsureRequirements(hostreqkit.EnsureOptions{Context: ctx, AutoInstall: true, Stdout: io.Discard, Stderr: io.Discard}, selected)
	return err
}

// declared is what the app itself says it runs of this computer. An app's own
// words for running are "develop" and "start"; the rest is for building it.
func (r runtime) declared(app scenario.Scenario, hasNode bool) (hostreq.Resolution, error) {
	var all hostreq.Resolution
	if len(app.Manifest.HostTools) == 0 {
		return all, nil
	}
	for _, when := range []string{"develop", "start"} {
		found, err := hostreq.Resolve(r.root, r.home, hostreq.ResolveOptions{ExcludeRoot: true, When: when, Resources: "none", Scenarios: "none", ScenarioPaths: []string{app.Path}})
		if err != nil {
			return all, err
		}
		for _, tool := range found.Tools {
			known := slices.ContainsFunc(all.Tools, func(one hostreqspec.ResolvedRequirement) bool { return one.Name == tool.Name })
			if !known && !(hasNode && tool.Name == nodejsruntime.ToolName) {
				all.Tools = append(all.Tools, tool)
			}
		}
	}
	return all, nil
}

// packaged is an app as it is known from its manifest, before it is here. The
// folder with it goes when done is called.
func (r runtime) packaged(manifest []byte) (app scenario.Scenario, done func(), err error) {
	dir, err := os.MkdirTemp("", "vrooli-app-needs-")
	if err != nil {
		return app, nil, err
	}
	done = func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, repocontractmeta.ProjectConfigDir, "service.json")
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
		err = os.WriteFile(path, manifest, 0o600)
	}
	if err == nil {
		app = scenario.Scenario{Path: dir, Packaged: true}
		app.Manifest, err = scenario.ReadService(path)
	}
	if err != nil {
		done()
	}
	return app, done, err
}

func (r runtime) Refusal(ctx context.Context, app string) (string, error) {
	document, err := operatorstate.New(operatorstate.Config{RepoRoot: r.root}).Load(ctx)
	if err != nil {
		return "", err
	}
	if document.AppMode(app) == operatorstate.ModePutAway {
		return "This app is put away. Bring it back first.", nil
	}
	selected, err := r.runner.SelectedRuntimeReleaseID(ctx, app)
	if err != nil {
		return "", err
	}
	if selected != "" {
		return "This app is held at one exact build. Let it go first.", nil
	}
	return "", nil
}

func (r runtime) EnsureCommand(_ context.Context, app string) error {
	manager, err := cliinstall.NewManager(r.root, r.home)
	if err != nil {
		return err
	}
	err = manager.EnsureScenarioCLI(app)
	// An app without a command is a whole app too, and one that could not be
	// built for lack of memory comes with a later start.
	if errors.Is(err, fs.ErrNotExist) || errors.As(err, new(*buildadmission.RefusedError)) {
		return nil
	}
	return err
}

func (r runtime) RemoveCommand(_ context.Context, command string) error {
	manager, err := cliinstall.NewManager(r.root, r.home)
	if err != nil {
		return err
	}
	_, err = manager.RemoveScenarioCLI(command)
	return err
}
