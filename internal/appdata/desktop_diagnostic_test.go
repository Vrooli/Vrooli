package appdata

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/config"
)

func captureDesktopLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func wantDesktopRefusal(t *testing.T, err error, stage DesktopStage, role DesktopRole, check DesktopCheck) *DesktopPathError {
	t.Helper()
	if err == nil {
		t.Fatalf("check passed, want %s/%s", role, check)
	}
	var pathErr *DesktopPathError
	if !errors.As(err, &pathErr) {
		t.Fatalf("error %T does not expose bounds: %v", err, err)
	}
	if pathErr.Stage != stage || pathErr.Role != role || pathErr.Check != check {
		t.Fatalf("bounds = %s/%s/%s, want %s/%s/%s", pathErr.Stage, pathErr.Role, pathErr.Check, stage, role, check)
	}
	if !errors.Is(err, unsafeFolder) {
		t.Fatalf("error %v lost the Refusal", err)
	}
	if err.Error() != string(unsafeFolder) {
		t.Fatalf("customer message = %q", err.Error())
	}
	return pathErr
}

func wantBoundedDesktopLog(t *testing.T, logs string, stage DesktopStage, role DesktopRole, check DesktopCheck, private ...string) {
	t.Helper()
	for _, field := range []string{
		`"stage":"` + string(stage) + `"`,
		`"role":"` + string(role) + `"`,
		`"category":"` + string(check) + `"`,
	} {
		if !strings.Contains(logs, field) {
			t.Errorf("log %q does not contain %s", logs, field)
		}
	}
	for _, value := range private {
		if value != "" && strings.Contains(logs, value) {
			t.Errorf("log leaked private value %q: %s", value, logs)
		}
	}
}

func TestDesktopMissingHomeReportsBoundedRefusal(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "missing-home")
	logs := captureDesktopLogs(t)
	s := OpenDesktop(home, filepath.Join(home, ".vrooli", "apps"), app, []byte("anchor"))
	_, _, err := s.Ownership()
	pathErr := wantDesktopRefusal(t, err, DesktopStageDirectory, DesktopRoleHome, DesktopCheckMissing)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error %v lost the missing home cause", err)
	}
	var osErr *fs.PathError
	if !errors.As(err, &osErr) {
		t.Fatalf("error %v lost the OS path error", err)
	}
	if pathErr.Err == nil {
		t.Fatal("missing home has no unwrapped cause")
	}
	if strings.Contains(err.Error(), home) {
		t.Fatalf("customer message leaked home: %v", err)
	}
	wantBoundedDesktopLog(t, logs.String(), DesktopStageDirectory, DesktopRoleHome, DesktopCheckMissing, home, app)
	if _, statErr := os.Lstat(home); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("missing home was created: %v", statErr)
	}
}

func TestDesktopOutsidePathReportsBoundedRefusal(t *testing.T) {
	c := newComputer(t)
	outside := t.TempDir()
	logs := captureDesktopLogs(t)
	s := OpenDesktop(c.home, outside, app, []byte("anchor"))
	_, _, err := s.Ownership()
	wantDesktopRefusal(t, err, DesktopStageDirectory, DesktopRoleApps, DesktopCheckOutside)
	if strings.Contains(err.Error(), outside) || strings.Contains(err.Error(), c.home) {
		t.Fatalf("customer message leaked paths: %v", err)
	}
	wantBoundedDesktopLog(t, logs.String(), DesktopStageDirectory, DesktopRoleApps, DesktopCheckOutside, c.home, outside, app)
	if _, statErr := os.Lstat(filepath.Join(outside, app)); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("refused outside path was created: %v", statErr)
	}
}

func TestDesktopInvalidInputsReportBoundedRefusal(t *testing.T) {
	c := newComputer(t)
	for _, tc := range []struct {
		name  string
		home  string
		app   string
		role  DesktopRole
		check DesktopCheck
	}{
		{"home", "relative-home", app, DesktopRoleHome, DesktopCheckInvalidHome},
		{"app", c.home, "Not A Slug", DesktopRoleApp, DesktopCheckInvalidApp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureDesktopLogs(t)
			s := OpenDesktop(tc.home, filepath.Join(c.home, ".vrooli", "apps"), tc.app, []byte("anchor"))
			_, _, err := s.Ownership()
			wantDesktopRefusal(t, err, DesktopStagePaths, tc.role, tc.check)
			wantBoundedDesktopLog(t, logs.String(), DesktopStagePaths, tc.role, tc.check, tc.home, tc.app)
		})
	}
}

func TestDesktopUnsafeExistingLeafReportsAliasAndPrivacy(t *testing.T) {
	t.Run("alias", func(t *testing.T) {
		c := newComputer(t)
		s := c.desktop()
		c.must(config.EnsurePrivateDirectory(c.appsRoot(), config.PrivatePathPolicy{}))
		c.must(config.EnsurePrivateDirectory(filepath.Join(c.appsRoot(), ".locks"), config.PrivatePathPolicy{}))
		c.write(s.dir, "not a folder")
		logs := captureDesktopLogs(t)
		_, _, err := s.Ownership()
		wantDesktopRefusal(t, err, DesktopStageDirectory, DesktopRoleApp, DesktopCheckAlias)
		wantBoundedDesktopLog(t, logs.String(), DesktopStageDirectory, DesktopRoleApp, DesktopCheckAlias, c.home, s.dir, app)
		c.want(s.dir, "not a folder")
	})
	t.Run("privacy", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX mode check")
		}
		c := newComputer(t)
		s := c.desktop()
		for _, dir := range []string{c.appsRoot(), filepath.Join(c.appsRoot(), ".locks"), s.dir} {
			c.must(config.EnsurePrivateDirectory(dir, config.PrivatePathPolicy{}))
		}
		c.must(os.Chmod(s.dir, 0o755))
		t.Cleanup(func() { _ = os.Chmod(s.dir, 0o700) })
		logs := captureDesktopLogs(t)
		_, _, err := s.Ownership()
		wantDesktopRefusal(t, err, DesktopStageDirectory, DesktopRoleApp, DesktopCheckPrivacy)
		wantBoundedDesktopLog(t, logs.String(), DesktopStageDirectory, DesktopRoleApp, DesktopCheckPrivacy, c.home, s.dir, app)
	})
}

func TestDesktopUnreadablePathReportsBoundedRefusal(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no folder can be closed to this user")
	}
	c := newComputer(t)
	blocked := filepath.Join(c.home, ".vrooli")
	c.must(os.MkdirAll(blocked, 0o700))
	c.must(os.Chmod(blocked, 0))
	t.Cleanup(func() { _ = os.Chmod(blocked, 0o700) })
	logs := captureDesktopLogs(t)
	s := c.desktop()
	_, _, err := s.Ownership()
	wantDesktopRefusal(t, err, DesktopStageDirectory, DesktopRoleApps, DesktopCheckUnreadable)
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("error %v lost the OS permission cause", err)
	}
	wantBoundedDesktopLog(t, logs.String(), DesktopStageDirectory, DesktopRoleApps, DesktopCheckUnreadable, c.home, blocked, app)
}

func TestDesktopSafeExistingLeavesStayQuiet(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	stored, err := s.stored()
	c.must(err)
	dirs := append([]string{c.appsRoot(), filepath.Join(c.appsRoot(), ".locks"), s.dir}, stored...)
	for _, dir := range dirs {
		c.must(config.EnsurePrivateDirectory(dir, config.PrivatePathPolicy{}))
	}
	logs := captureDesktopLogs(t)
	owner, found, err := s.Ownership()
	c.must(err)
	if found || owner.Binding == "" {
		t.Fatalf("owner = %+v found=%v", owner, found)
	}
	c.must(s.ClaimDesktop("Publisher"))
	record, found, err := s.Ownership()
	c.must(err)
	if !found || record.Publisher != "Publisher" || record.Binding != owner.Binding {
		t.Fatalf("record = %+v found=%v", record, found)
	}
	if logs.Len() != 0 {
		t.Fatalf("successful desktop checks logged: %s", logs.String())
	}
}
