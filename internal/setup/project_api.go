package setup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/envkit-go"
	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/projectapi"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"
)

// Vrooli's own API is started by `vrooli develop` and kept up by the runtime
// supervisor. Both come through this file.

// apiState is what the API's port says when it is asked.
type apiState int

const (
	apiGone   apiState = iota // nobody answers there
	apiStuck                  // something holds the port, and cannot serve
	apiServes                 // it answers; what else runs badly on this computer is not its fault
)

// askAPI asks more than once before it calls a slow API stuck: on a loaded
// computer one late answer is ordinary, and stopping a working API is not.
func askAPI(port int) apiState {
	client := &http.Client{Timeout: tuning.SetupHTTPProbeTimeout()}
	for range 3 {
		response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
		if errors.Is(err, syscall.ECONNREFUSED) {
			return apiGone
		}
		if err != nil {
			continue
		}
		_ = response.Body.Close()
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			return apiServes
		}
	}
	return apiStuck
}

// Resolve once for both the health probe and the launched API. An invalid
// explicit selection must never redirect a restart to the default port.
func resolveAPIPort(dotenv, manifest map[string]string) (int, error) {
	const key = "VROOLI_API_PORT"
	for _, value := range []string{dotenv[key], os.Getenv(key), manifest[key]} {
		raw := strings.TrimSpace(value)
		if raw == "" {
			continue
		}
		port, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || port == 0 {
			return 0, fmt.Errorf("%s must be an integer from 1 to 65535", key)
		}
		return int(port), nil
	}
	return projectapi.DefaultPort, nil
}

// apiSettings are the port and the environment the API is started with.
func (s *setupService) apiSettings(root, home string, project scenario.Scenario) (int, []string, error) {
	manager, err := s.deps.newPortsManager(root, home)
	if err != nil {
		return 0, nil, err
	}
	projectEnv, err := manager.BuildProjectEnvironment(project)
	if err != nil {
		return 0, nil, err
	}
	// Read, not set: the supervisor that asks for this lives on, and its other
	// work must not change with the API's settings.
	own, err := s.deps.loadDotEnv(filepath.Join(root, ".env"))
	if err != nil {
		return 0, nil, err
	}
	base := envkit.Env(os.Environ())
	for key, value := range own {
		base = append(base, key+"="+value)
	}
	overlay := make(envkit.Env, 0, len(projectEnv.EnvVars))
	for key, value := range projectEnv.EnvVars {
		overlay = append(overlay, key+"="+value)
	}
	env := envkit.WithOverlay(base, envkit.ForeignScenario, overlay)
	port, err := resolveAPIPort(own, projectEnv.EnvVars)
	if err != nil {
		return 0, nil, err
	}
	return port, envkit.WithOverlay(env, envkit.SameScenario, envkit.Env{"VROOLI_API_PORT=" + strconv.Itoa(port)}), nil
}

// ensureAPI makes the API answer, with the installed program. It leaves one that
// does so alone, unless restart is set, and one start at a time happens on this
// computer.
func (s *setupService) ensureAPI(ctx context.Context, root, home string, port int, env []string, restart bool, stdout, stderr io.Writer) error {
	release, err := lockProjectAPI(ctx, home)
	if err != nil {
		return err
	}
	defer release()
	state := s.deps.askAPI(port)
	restart = restart || state == apiServes && s.deps.outdatedAPI(port, root, home) != ""
	timeout := tuning.SetupOperationTimeout()
	if state != apiServes || restart {
		stopped := s.deps.stopProjectAPI(port)
		if restart && len(stopped) == 0 && state == apiServes {
			return fmt.Errorf("restart requested but no managed vrooli-api process owns port %d", port)
		}
		for _, pid := range stopped {
			_, _ = fmt.Fprintf(stdout, "[INFO]    Stopped managed vrooli-api (pid %d) on port %d\n", pid, port)
		}
		spec, err := buildAPILaunchSpec(root, home, env, port)
		if err != nil {
			return err
		}
		timeout = developHealthTimeout(spec)
		if err := s.deps.startProjectAPI(root, spec, stdout, stderr); err != nil {
			return err
		}
	}
	return s.deps.healthCheck(port, timeout)
}

func lockProjectAPI(ctx context.Context, home string) (func(), error) {
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(state, "locks")
	if _, err := config.EnsureOwnedDir(dir); err != nil {
		return nil, err
	}
	release, err := platform.AcquireFileLockContext(ctx, filepath.Join(dir, "vrooli-api.lock"))
	if err != nil {
		return nil, fmt.Errorf("wait for another start of the vrooli-api: %w", err)
	}
	return release, nil
}

// placeAPI gives the held API a scope of its own among the services, as apps and
// engines have. In the scope of whoever ran the command it would end with them.
func placeAPI(pid int) error {
	var launch [16]byte
	if _, err := rand.Read(launch[:]); err != nil {
		return err
	}
	_, _, err := platform.AdoptIntoScope(platform.AdoptSpec{
		PID: pid, Slice: platform.ServicesSlice, Description: "Vrooli API",
		Scope: scenarioruntime.ServiceLaunchScopeName("vrooli", "api", hex.EncodeToString(launch[:])),
	})
	if errors.Is(err, platform.ErrUnsupported) {
		return nil // this system has no scopes; a detached process outlives its starter
	}
	return err
}

// startOwned starts a command that outlives this program, held until it is in
// its own place, so that nothing it starts is born elsewhere.
func startOwned(cmd *exec.Cmd, place func(pid int) error) error {
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true}); err != nil {
		return err
	}
	held, err := platform.StartHeld(cmd, nil)
	if err != nil {
		return err
	}
	if err = place(held.Pid()); err != nil {
		err = fmt.Errorf("give it a place of its own: %w", err)
	} else if err = held.Release(); err == nil {
		return nil
	}
	held.Abort()
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return err
}

const (
	apiLook = 15 * time.Second
	// A start by somebody else gets one look to come up. One that hangs gets two
	// minutes: it may only be slow.
	apiGoneLooks, apiStuckLooks = 2, 8
	apiRetryLimit               = 5 * time.Minute
)

// ProjectAPI is Vrooli's own API for an install and for the way back. What it
// needs is read when it is opened, so that nothing is opened later by a program
// that is newer than the records.
type ProjectAPI struct {
	service    *setupService
	root, home string
	port       int
	env        []string
}

func OpenProjectAPI(root, home string) (*ProjectAPI, error) {
	s := newSetupService(defaultSetupDeps(root))
	project, err := s.deps.loadProject(root)
	if err != nil {
		return nil, err
	}
	port, env, err := s.apiSettings(root, home, project)
	if err != nil {
		return nil, err
	}
	return &ProjectAPI{service: s, root: root, home: home, port: port, env: env}, nil
}

// Stop is for the way back: nothing starts the API again while the supervisor
// is gone.
func (a *ProjectAPI) Stop() { a.service.deps.stopProjectAPI(a.port) }

// Start makes the installed API answer and changes nothing else on this
// computer.
func (a *ProjectAPI) Start(ctx context.Context, out io.Writer) error {
	return a.service.ensureAPI(ctx, a.root, a.home, a.port, a.env, false, out, out)
}

// Reads asks whether the API is the installed one and can read the records.
// That it answers is not enough: an older one answers too, and then has nothing
// to say.
func (a *ProjectAPI) Reads(ctx context.Context) error {
	if program := a.service.deps.outdatedAPI(a.port, a.root, a.home); program != "" {
		return fmt.Errorf("another one still answers: %s", program)
	}
	return recordsReadBy(ctx, fmt.Sprintf("http://127.0.0.1:%d/health", a.port))
}

func recordsReadBy(ctx context.Context, health string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, health, nil)
	if err != nil {
		return err
	}
	response, err := (&http.Client{Timeout: tuning.SetupOperationTimeout()}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var said struct {
		Records string `json:"records"`
	}
	if err := json.NewDecoder(response.Body).Decode(&said); err != nil {
		return fmt.Errorf("read its answer: %w", err)
	}
	switch said.Records {
	case "ok":
		return nil
	case "":
		return errors.New("it doesn't say whether it can read the records")
	default:
		return fmt.Errorf("it can't read the records: %s", said.Records)
	}
}

// KeepProjectAPI starts Vrooli's own API again when it is gone, until ctx ends,
// and once, at its own start, puts the installed one in the place of an
// outdated one. The runtime supervisor runs it, and every install starts that
// again.
func KeepProjectAPI(ctx context.Context, root, home string, logf func(string, ...any)) error {
	a, err := OpenProjectAPI(root, home)
	if err != nil {
		return err
	}
	outdated := func() bool { return a.service.deps.outdatedAPI(a.port, root, home) != "" }
	return a.service.keepAPI(ctx, a.port, logf, outdated, func() error { return a.Start(ctx, io.Discard) })
}

func (s *setupService) keepAPI(ctx context.Context, port int, logf func(string, ...any), outdated func() bool, ensure func() error) error {
	looks, wait, last, current := 0, apiLook, "", false
	for {
		if err := s.deps.sleep(ctx, wait); err != nil {
			return nil //nolint:nilerr // the supervisor is stopping
		}
		wait = apiLook
		state := s.deps.askAPI(port)
		if state == apiServes {
			if current = current || !outdated(); current {
				looks, last = 0, ""
				continue
			}
		}
		looks++
		if state != apiServes && (looks < apiGoneLooks || (state == apiStuck && looks < apiStuckLooks)) {
			continue
		}
		if err := ensure(); err != nil {
			if err.Error() != last {
				logf("the installed vrooli-api did not start: %v", err)
			}
			last = err.Error()
			wait = min(apiLook*time.Duration(looks), apiRetryLimit)
			continue
		}
		if state == apiServes {
			logf("the vrooli-api was from another version and was replaced by the installed one")
		} else {
			logf("the vrooli-api was down and answers again")
		}
		looks, last = 0, ""
	}
}

func sleepFor(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
