package desktophelper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

// EnrollmentStatus omits login IDs, host identities, paths and credentials.
type EnrollmentStatus struct {
	State     string `json:"state"`
	Desktop   string `json:"desktop,omitempty"`
	Reason    string `json:"reason,omitempty"`
	SurfaceID string `json:"surface_id,omitempty"`
}

type LocalEnrollment struct {
	env      environment.Reader
	host     string
	activate func(string) error
	resolve  func(context.Context, environment.Reader) (Config, error)
	open     OpenLogin
	prompt   func(environment.Reader, Config) (func(context.Context) error, error)
	busy     atomic.Bool
}

func NewLocalEnrollment(env environment.Reader, host string, activate func(string) error) *LocalEnrollment {
	return &LocalEnrollment{env: env, host: host, activate: activate, resolve: currentLogin, open: OpenDesktopLogin, prompt: desktopPrompt}
}

func currentLogin(ctx context.Context, env environment.Reader) (Config, error) {
	read := func(key string) string { return environment.Value(env, key) }
	id := read("XDG_SESSION_ID")
	kind := strings.ToLower(read("XDG_SESSION_TYPE"))
	if activeWaylandSession(SessionEnvironment{SessionType: kind, WaylandDisplay: read("WAYLAND_DISPLAY")}) || (kind == "" && read("DISPLAY") == "") {
		active, backend, err := wayland.ActiveLogin(ctx)
		if err != nil {
			return Config{}, err
		}
		if (id != "" && id != active) || kind != "" && kind != "wayland" {
			return Config{}, ErrLoginChanged
		}
		return Config{SessionID: active, WaylandBackend: backend}, nil
	}
	display, local := strings.CutPrefix(read("DISPLAY"), ":")
	n, err := strconv.ParseUint(strings.TrimSuffix(display, ".0"), 10, 16)
	if !local || err != nil || id == "" || id == "active-user" || kind != "" && kind != "x11" {
		return Config{}, ErrLoginChanged
	}
	auth := read("XAUTHORITY")
	if auth == "" {
		auth = filepath.Join(read("HOME"), ".Xauthority")
	}
	if !filepath.IsAbs(auth) || filepath.Clean(auth) != auth {
		return Config{}, ErrLoginChanged
	}
	return Config{SessionID: id, Display: uint16(n), XAuthorityFile: auth}, nil
}

func unavailable(reason string) EnrollmentStatus {
	return EnrollmentStatus{State: "unavailable", Reason: reason}
}

func enrollmentFailure(err error) EnrollmentStatus {
	switch {
	case errors.Is(err, wayland.ErrCompositor):
		return unavailable("compositor")
	case errors.Is(err, ErrSharingUnavailable):
		return unavailable("portal")
	case errors.Is(err, errPromptUnavailable):
		return unavailable("dialog")
	case errors.Is(err, errNotConfirmed):
		return unavailable("declined")
	default:
		return unavailable("login")
	}
}

// Setup is called only from an explicit Studio check or confirmation. Checks
// cannot start the owner, request screen sharing or create a directory.
func (s *LocalEnrollment) Setup(ctx context.Context, confirm bool) EnrollmentStatus {
	if runtime.GOOS != "linux" {
		return unavailable("unsupported")
	}
	if s == nil || s.activate == nil || s.host == "" || strings.TrimSpace(environment.Value(s.env, "VROOLI_RUNTIME_INSTANCE_ID")) == "" {
		return unavailable("runtime")
	}
	if !s.busy.CompareAndSwap(false, true) {
		return unavailable("busy")
	}
	defer s.busy.Store(false)
	if environment.Value(s.env, OwnerEnv) != "" || environment.Value(s.env, HelperEnv) != "" {
		return unavailable("managed")
	}
	dir := RuntimeOwnerDirectory(s.env)
	if dir == "" {
		return unavailable("runtime")
	}
	ownerPath := filepath.Join(dir, "owner.json")
	existing := false
	var current OwnerBootstrap
	if _, err := os.Lstat(dir); err == nil {
		if checkPrivateDirectory(dir) != nil {
			return unavailable("managed")
		}
		current, err = LoadOwnerBootstrap(ownerPath)
		if err != nil || current.ConfirmOnDesktop || current.OperatorSubject != "" || current.DeviceID != hostdesktop.ID ||
			current.Helper.Surface.Target.HostNodeID != s.host || current.HelperConfigPath != filepath.Join(dir, "helper.json") {
			return unavailable("managed")
		}
		existing = true
	} else if !os.IsNotExist(err) {
		return unavailable("managed")
	}
	timeout := 8 * time.Second
	if confirm {
		timeout += 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cfg, err := s.resolve(ctx, s.env)
	if err != nil {
		return enrollmentFailure(err)
	}
	if existing && !reflect.DeepEqual(current, ownerConfig(dir, s.host, cfg, OwnerBootstrap{DeviceID: hostdesktop.ID})) {
		return unavailable("managed")
	}
	prompt, err := s.prompt(s.env, cfg)
	if err != nil {
		return enrollmentFailure(err)
	}
	if prompt == nil {
		return unavailable("dialog")
	}
	if !confirm {
		prompt = nil
	}
	if err := VerifyLogin(ctx, &cfg, s.open, prompt); err != nil {
		return enrollmentFailure(err)
	}
	status := EnrollmentStatus{State: "eligible", Desktop: cfg.WaylandBackend}
	if status.Desktop == "" {
		status.Desktop = "x11"
	}
	if existing {
		status.State = "configured"
	}
	if !confirm {
		return status
	}
	if ctx.Err() != nil || RuntimeOwnerDirectory(s.env) != dir {
		return unavailable("runtime")
	}
	if !existing {
		current, err = createDesktopOwner(dir, s.host, cfg, OwnerBootstrap{DeviceID: hostdesktop.ID})
		if err != nil {
			return unavailable("managed")
		}
	}
	// An owner could have been pinned or replaced while the user was deciding.
	if checkPrivateDirectory(dir) != nil {
		return unavailable("managed")
	}
	fresh, err := LoadOwnerBootstrap(ownerPath)
	if err != nil || !reflect.DeepEqual(current, fresh) {
		return unavailable("managed")
	}
	if err = s.activate(ownerPath); err != nil {
		return unavailable("helper")
	}
	status.State = "starting"
	return status
}
