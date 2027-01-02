package bundleruntime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/api"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
)

// The supervisor owns exactly one child and private UI per installed app.
// Access to the registry, path and status is serialized by stateMu. Closing
// done publishes the cleanup result after both listeners and the lock close.
type installedApp struct {
	status     api.AppStatus
	path       string
	cancel     context.CancelFunc
	ready      chan error
	done       chan struct{}
	cleanupErr error
}

func (a *installedApp) wait(ctx context.Context) error {
	select {
	case <-a.done:
		return a.cleanupErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Supervisor) stopInstalledApps(ctx context.Context) error {
	s.stateMu.Lock()
	var apps []*installedApp
	for _, a := range s.installedApps {
		a.cancel()
		a.status.Running = false
		apps = append(apps, a)
	}
	s.stateMu.Unlock()
	var result error
	for _, a := range apps {
		result = errors.Join(result, a.wait(ctx))
	}
	return result
}

func (s *Supervisor) personalAppsEnabled() bool {
	if s.appCatalog == nil || s.opts.DryRun {
		return false
	}
	p := s.activeDesktopProfile()
	return p != nil && p.Mode == "personal_local"
}

func (s *Supervisor) InstalledApp(ctx context.Context, action string, req api.AppRequest) (api.AppStatus, error) {
	var empty api.AppStatus
	if !repocontract.IsScenarioSlug(req.App) || !s.personalAppsEnabled() {
		return empty, errors.New("installed applications unavailable")
	}
	s.stateMu.Lock()
	if !s.started || s.runtimeCtx == nil || s.runtimeCtx.Err() != nil {
		s.stateMu.Unlock()
		return empty, errors.New("supervisor is not running")
	}
	a := s.installedApps[req.App]
	if action == "stop" {
		if a == nil || (req.Instance != "" && req.Instance != a.status.Instance) {
			s.stateMu.Unlock()
			return empty, nil
		}
		a.status.Running = false
		a.cancel()
		s.stateMu.Unlock()
		return empty, a.wait(ctx)
	}
	if action != "start" && action != "status" && action != "window" {
		s.stateMu.Unlock()
		return empty, errors.New("unknown application action")
	}
	if a != nil {
		defer s.stateMu.Unlock()
		if !a.status.Running || (req.Path != "" && req.Path != a.path) {
			// Refuse transitions while a start, stop or release change is in progress.
			return empty, errors.New("application is busy")
		}
		return a.status, nil
	}
	if action != "start" {
		s.stateMu.Unlock()
		return empty, nil
	}
	lifetime, cancel := context.WithCancel(s.runtimeCtx)
	a = &installedApp{cancel: cancel, ready: make(chan error, 1), done: make(chan struct{})}
	if s.installedApps == nil {
		s.installedApps = make(map[string]*installedApp)
	}
	s.installedApps[req.App] = a
	s.stateMu.Unlock()
	go func() {
		err := s.serveInstalledApp(ctx, lifetime, req, a)
		cancel()
		s.stateMu.Lock()
		delete(s.installedApps, req.App)
		close(a.done)
		s.stateMu.Unlock()
		if err != nil {
			a.ready <- errors.Join(err, a.cleanupErr)
		}
	}()
	select {
	case err := <-a.ready:
		if err != nil {
			return empty, err
		}
		s.stateMu.RLock()
		defer s.stateMu.RUnlock()
		if a != s.installedApps[req.App] || !a.status.Running {
			return empty, errors.New("application stopped during startup")
		}
		return a.status, nil
	case <-ctx.Done():
		cancel()
		return empty, ctx.Err()
	}
}

func (s *Supervisor) resolveInstalledApp(ctx context.Context, req api.AppRequest, home string) (component.DesktopApp, error) {
	c := s.appCatalog
	spec, err := component.ResolveDesktopApp(ctx, c.Contract, home, req.App, req.Path, c.PublicKey)
	if err != nil {
		return spec, err
	}
	// A signature alone does not imply a successful launch on this OS.
	// The checked catalog owns the exact allowed archive and receipt.
	digest := spec.ArchiveSHA256
	if !c.Included(digest) && spec.Proven {
		// A previous, still-signed release can be restored after the
		// catalog advances. Its signed startup evidence travels with it.
		return spec, nil
	}
	if !c.Qualified(digest) {
		return spec, errors.New("this app has not been qualified on this platform")
	}
	signed, err := c.Entry(digest)
	if err != nil {
		return spec, err
	}
	if signed.Entry.ID != req.App || signed.Entry.Release() != filepath.Base(spec.Path) {
		return spec, errors.New("installed application differs from the approved release")
	}
	return spec, nil
}

func (s *Supervisor) serveInstalledApp(request, lifetime context.Context, req api.AppRequest, a *installedApp) error {
	startup, cancel := context.WithTimeout(request, 45*time.Second)
	defer cancel()
	remove := context.AfterFunc(lifetime, cancel)
	defer remove()
	key, err := hex.DecodeString(s.envReader.Getenv(rendererKeyEnv))
	if err != nil || len(key) != 32 {
		return errors.New("a desktop window is required")
	}
	home, err := s.resolvePeerHome()
	if err != nil {
		return err
	}
	spec, err := s.resolveInstalledApp(startup, req, home)
	if err != nil {
		return err
	}
	return s.runInstalledApp(startup, lifetime, req.App, home, key, spec, a)
}

func (s *Supervisor) runInstalledApp(startup, lifetime context.Context, app, home string, key []byte, spec component.DesktopApp, a *installedApp) error {
	private := filepath.Join(filepath.Dir(spec.Path), ".runtime")
	access := config.PrivatePathPolicy{}
	unlock, err := config.AcquirePrivateFileLock(startup, filepath.Join(private, "run.lock"), access)
	if err != nil {
		return fmt.Errorf("acquire app session: %w", err)
	}
	defer unlock()
	proof := rand.Text()
	file := filepath.Join(private, "proof")
	if err := config.WritePrivateFileDurable(file, []byte(proof), 0600, access); err != nil {
		return err
	}
	defer func() { a.cleanupErr = config.RemovePrivateFileDurable(file, access) }()
	ui, err := s.dialer.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ui.Close()
	reservation, err := s.dialer.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	uiPort := ui.Addr().(*net.TCPAddr).Port
	apiPort := reservation.Addr().(*net.TCPAddr).Port
	env := spec.Environment(app, home, file, apiPort)
	for _, name := range []string{"SYSTEMROOT", "TEMP", "TMP", "TMPDIR"} {
		if v := s.envReader.Getenv(name); v != "" {
			env = append(env, name+"="+v)
		}
	}
	if err := reservation.Close(); err != nil {
		return err
	}
	if err := startup.Err(); err != nil {
		return err
	}
	// A successful launch outlives the control request. Retain the process
	// through normal shutdown so it can close its own database first.
	child, err := s.procRunner.Start(context.WithoutCancel(lifetime), spec.Binary, nil, env, spec.Path, nil, nil)
	if err != nil {
		return fmt.Errorf("start installed app: %w", err)
	}
	exited := make(chan struct{})
	go func() { _ = child.Wait(); close(exited) }()
	defer stopInstalledChild(child, exited)
	endpoint := "127.0.0.1:" + strconv.Itoa(apiPort)
	transport := &http.Transport{DialContext: s.dialer.DialContext, ResponseHeaderTimeout: 30 * time.Second}
	defer transport.CloseIdleConnections()
	err = checkAppIngress(startup, exited, transport, endpoint, spec.Health, proof)
	if err != nil {
		return err
	}
	// The API reads the file once at startup. Keep no reusable credential
	// on disk for the rest of this process lifetime.
	if err := config.RemovePrivateFileDurable(file, access); err != nil {
		return err
	}
	instance := rand.Text()
	handler := s.installedUI(key, app, instance, uiPort, spec.UI, transport, endpoint, proof)
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	serving := make(chan struct{})
	go func() { _ = server.Serve(ui); close(serving) }()
	defer func() { _ = server.Close(); <-serving }()
	if err := startup.Err(); err != nil {
		return err
	}
	if !s.personalAppsEnabled() {
		return errors.New("desktop authentication changed")
	}
	s.stateMu.Lock()
	a.path = spec.Path
	a.status = api.AppStatus{Running: true, Port: uiPort, Instance: instance}
	s.stateMu.Unlock()
	a.ready <- nil
	select {
	case <-exited:
	case <-serving:
	case <-lifetime.Done():
	}
	s.stateMu.Lock()
	a.status.Running = false
	s.stateMu.Unlock()
	return nil
}

func stopInstalledChild(child infra.Process, exited <-chan struct{}) {
	select {
	case <-exited:
		return
	default:
	}
	_ = infra.StopProcess(child)
	select {
	case <-exited:
	case <-time.After(4 * time.Second):
		_ = child.Kill()
		<-exited
	}
}
