package desktophelper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

type enrollmentLogin struct {
	sharing, current             error
	closed, prompts, activations int
	decision                     func(context.Context) error
}

func (l *enrollmentLogin) CheckSession(context.Context) error { return l.current }
func (l *enrollmentLogin) CheckSharing(context.Context) error { return l.sharing }
func (l *enrollmentLogin) Close() error                       { l.closed++; return nil }

func enrollmentFixture(t *testing.T) (*LocalEnrollment, *enrollmentLogin, string) {
	t.Helper()
	root := testutil.SocketDir(t)
	env := environment.MapReader{"XDG_RUNTIME_DIR": root, "VROOLI_RUNTIME_INSTANCE_ID": "fixture"}
	dir := RuntimeOwnerDirectory(env)
	require.NotEmpty(t, dir)
	login := &enrollmentLogin{}
	setup := NewLocalEnrollment(env, "fixture-host", func(path string) error {
		require.Equal(t, filepath.Join(dir, "owner.json"), path)
		login.activations++
		return nil
	})
	setup.resolve = func(context.Context, environment.Reader) (Config, error) {
		return Config{WaylandBackend: "gnome", SessionID: "42"}, nil
	}
	setup.open = func(_ context.Context, cfg Config) (Login, error) {
		require.Equal(t, Config{WaylandBackend: "gnome", SessionID: "42"}, cfg)
		return login, nil
	}
	setup.prompt = func(environment.Reader, Config) (func(context.Context) error, error) {
		return func(ctx context.Context) error {
			login.prompts++
			if login.decision != nil {
				return login.decision(ctx)
			}
			return nil
		}, nil
	}
	return setup, login, dir
}

func TestLocalEnrollmentRequiresDesktopConsentAndCreatesOnlyStudioOwner(t *testing.T) {
	s, l, dir := enrollmentFixture(t)
	ctx := t.Context()
	require.Equal(t, EnrollmentStatus{State: "eligible", Desktop: "gnome"}, s.Setup(ctx, false))
	require.NoDirExists(t, dir)
	require.Zero(t, l.prompts)
	require.Zero(t, l.activations)
	l.decision = func(ctx context.Context) error {
		require.Equal(t, unavailable("busy"), s.Setup(ctx, true))
		return nil
	}
	require.Equal(t, EnrollmentStatus{State: "starting", Desktop: "gnome"}, s.Setup(ctx, true))
	require.Equal(t, 1, l.prompts)
	require.Equal(t, 1, l.activations)
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, "owner.json", files[0].Name())
	path := filepath.Join(dir, "owner.json")
	stat, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), stat.Mode().Perm())
	owner, err := LoadOwnerBootstrap(path)
	require.NoError(t, err)
	require.Equal(t, hostdesktop.ID, owner.DeviceID)
	require.Equal(t, "fixture-host", owner.Helper.Surface.Target.HostNodeID)
	require.Equal(t, "42", owner.Helper.SessionID)
	require.Empty(t, owner.OperatorSubject)
	require.False(t, owner.ConfirmOnDesktop)
	require.Empty(t, owner.Helper.AccessibilitySocket)
	require.Error(t, PinPortalOperator(path, owner, "account"))
	require.Equal(t, "configured", s.Setup(ctx, false).State)
	require.Equal(t, "starting", s.Setup(ctx, true).State)
	after, err := os.Stat(path)
	require.NoError(t, err)
	require.True(t, os.SameFile(stat, after))
	require.Equal(t, 2, l.prompts)
	require.Equal(t, 4, l.closed)
	s.resolve = func(context.Context, environment.Reader) (Config, error) {
		return Config{SessionID: "43", WaylandBackend: "gnome"}, nil
	}
	require.Equal(t, unavailable("managed"), s.Setup(ctx, true))
	require.Equal(t, 2, l.prompts)
}

func TestLocalEnrollmentStopsBeforeEnrollment(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		edit         func(*LocalEnrollment, *enrollmentLogin)
	}{
		{"installed", "runtime", func(s *LocalEnrollment, _ *enrollmentLogin) {
			s.env.(environment.MapReader)["VROOLI_DESKTOP_MODE"] = "true"
		}},
		{"variant", "runtime", func(s *LocalEnrollment, _ *enrollmentLogin) { s.env.(environment.MapReader)["VROOLI_VARIANT"] = "test" }},
		{"outside live runtime", "runtime", func(s *LocalEnrollment, _ *enrollmentLogin) {
			delete(s.env.(environment.MapReader), "VROOLI_RUNTIME_INSTANCE_ID")
		}},
		{"explicit helper", "managed", func(s *LocalEnrollment, _ *enrollmentLogin) {
			s.env.(environment.MapReader)[HelperEnv] = "/fixture/helper.json"
		}},
		{"no compositor", "compositor", func(s *LocalEnrollment, _ *enrollmentLogin) {
			s.resolve = func(context.Context, environment.Reader) (Config, error) { return Config{}, wayland.ErrCompositor }
		}},
		{"no sharing support", "portal", func(_ *LocalEnrollment, l *enrollmentLogin) { l.sharing = errors.New("unavailable") }},
		{"no prompt", "dialog", func(s *LocalEnrollment, _ *enrollmentLogin) {
			s.prompt = func(environment.Reader, Config) (func(context.Context) error, error) { return nil, nil }
		}},
		{"declined", "declined", func(_ *LocalEnrollment, l *enrollmentLogin) {
			l.decision = func(context.Context) error { return errNotConfirmed }
		}},
		{"login changed during prompt", "login", func(_ *LocalEnrollment, l *enrollmentLogin) {
			l.decision = func(context.Context) error { l.current = ErrLoginChanged; return nil }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, l, dir := enrollmentFixture(t)
			tc.edit(s, l)
			require.Equal(t, unavailable(tc.reason), s.Setup(t.Context(), true))
			require.NoDirExists(t, dir)
			require.Zero(t, l.activations)
			if l.decision == nil {
				require.Zero(t, l.prompts)
			}
		})
	}
}

func TestLocalEnrollmentDoesNotReplacePinsOrOwnersDuringConfirmation(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		s, l, dir := enrollmentFixture(t)
		var original OwnerBootstrap
		pin := func(context.Context) error {
			cfg, err := CreatePortalOwner(dir, "fixture-host", hostdesktop.ID, "operator", Config{WaylandBackend: "gnome", SessionID: "42"})
			original = cfg
			return err
		}
		if concurrent {
			l.decision = pin
		} else {
			require.NoError(t, pin(t.Context()))
		}
		require.Equal(t, unavailable("managed"), s.Setup(t.Context(), true))
		require.Zero(t, l.activations)
		require.Equal(t, concurrent, l.prompts == 1)
		pinned, err := LoadOwnerBootstrap(filepath.Join(dir, "owner.json"))
		require.NoError(t, err)
		require.Equal(t, original, pinned)
	}
}

func TestLocalEnrollmentOnlyAcceptsLocalX11(t *testing.T) {
	env := environment.MapReader{"DISPLAY": ":14.0", "XDG_SESSION_ID": "c7", "XDG_SESSION_TYPE": "x11", "HOME": "/fixture"}
	cfg, err := currentLogin(t.Context(), env)
	require.NoError(t, err)
	require.Equal(t, Config{SessionID: "c7", Display: 14, XAuthorityFile: "/fixture/.Xauthority"}, cfg)
	for _, display := range []string{"localhost:14", ":14.1", ":0;id", ":65536", ""} {
		env["DISPLAY"] = display
		_, err = currentLogin(t.Context(), env)
		require.ErrorIs(t, err, ErrLoginChanged)
	}
	env["DISPLAY"] = ":14"
	env["XAUTHORITY"] = "../cookie"
	_, err = currentLogin(t.Context(), env)
	require.ErrorIs(t, err, ErrLoginChanged)
}

func TestLocalEnrollmentDismissedBeforeCommitAndRetryAfterHelperError(t *testing.T) {
	s, login, dir := enrollmentFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	login.decision = func(context.Context) error { cancel(); return nil }
	require.Equal(t, unavailable("login"), s.Setup(ctx, true))
	require.Zero(t, login.activations)
	require.NoDirExists(t, dir)

	login.decision = nil
	activate := s.activate
	s.activate = func(string) error { return errors.New("synthetic helper failure") }
	require.Equal(t, unavailable("helper"), s.Setup(t.Context(), true))
	owner := filepath.Join(dir, "owner.json")
	before, err := os.Stat(owner)
	require.NoError(t, err)
	s.activate = activate
	require.Equal(t, "configured", s.Setup(t.Context(), false).State)
	require.Zero(t, login.activations)
	require.Equal(t, "starting", s.Setup(t.Context(), true).State)
	after, err := os.Stat(owner)
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after))
	require.Equal(t, 1, login.activations)
}
