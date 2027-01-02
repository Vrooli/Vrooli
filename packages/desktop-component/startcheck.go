package desktopcomponent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"time"
)

// StartCheckFile is what packaging leaves beside an app package after it tried
// to start the app from it.
const StartCheckFile = "started.json"

// StartCheck says whether an app started from its package and answered, in an
// empty home and with nothing of the computer it was made on.
type StartCheck struct {
	SchemaVersion int `json:"schema_version"`
	// SHA256 is the package that was tried.
	SHA256    string    `json:"sha256"`
	Started   bool      `json:"started"`
	Reason    string    `json:"reason,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	// Private desktop starts additionally identify the extracted tree,
	// platform and isolation used. A generic or emulated success cannot
	// qualify a desktop package.
	OS         string           `json:"os,omitempty"`
	Arch       string           `json:"arch,omitempty"`
	TreeSHA256 string           `json:"tree_sha256,omitempty"`
	Isolation  string           `json:"isolation,omitempty"`
	Windows    WindowsIsolation `json:"windows,omitzero"`
}

// WindowsIsolation identifies an isolated release-worker session. It is
// neither a native installer result nor a claim about an ordinary user task.
type WindowsIsolation struct {
	HostBuild           uint32 `json:"host_build"`
	CheckerSHA256       string `json:"checker_sha256"`
	SandboxSHA256       string `json:"sandbox_sha256"`
	ConfigurationSHA256 string `json:"configuration_sha256"`
	SessionSHA256       string `json:"session_sha256"`
}

func (w WindowsIsolation) valid() bool {
	return w.HostBuild >= 26100 && digest.MatchString(w.CheckerSHA256) && digest.MatchString(w.SandboxSHA256) &&
		digest.MatchString(w.ConfigurationSHA256) && digest.MatchString(w.SessionSHA256)
}

// RequireStarted refuses a staged app that has not been seen to start from
// exactly this package. Nobody may be offered an app that cannot run.
func RequireStarted(stage string, entry Entry) error {
	_, err := entry.WithStartProof(stage)
	return err
}

// WithStartProof binds the positive isolated check to the description before
// release signing. The separate stage receipt must still match on recheck.
func (entry Entry) WithStartProof(stage string) (Entry, error) {
	raw, err := readSmallFile(filepath.Join(stage, StartCheckFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Entry{}, errors.New("nobody has seen this app start from its package yet; package it again")
	}
	if err != nil {
		return Entry{}, err
	}
	var check StartCheck
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&check); err != nil {
		return Entry{}, fmt.Errorf("read the start check: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return Entry{}, errors.New("expected one startup check")
	}
	if check.SHA256 != entry.SHA256 {
		return Entry{}, errors.New("the start check is about another package; package the app again")
	}
	if !check.Started {
		return Entry{}, fmt.Errorf("the app did not start from its package: %s", check.Reason)
	}
	if entry.Desktop != nil {
		if entry.Startup != nil && *entry.Startup != check {
			return Entry{}, errors.New("the startup evidence has changed since the package was reviewed")
		}
		entry.Startup = &check
		if !entry.HasDesktopProof() {
			return Entry{}, errors.New("this desktop app needs a successful isolated startup check on its target")
		}
	}
	return entry, nil
}

// HasDesktopProof is meaningful only after verifying the signed entry.
func (e Entry) HasDesktopProof() bool {
	c := e.Startup
	if e.Kind != KindApp || e.Desktop == nil || c == nil {
		return false
	}
	if e.OS == "windows" && !c.Windows.valid() || e.OS != "windows" && c.Windows != (WindowsIsolation{}) {
		return false
	}
	isolation := DesktopIsolation(e.OS)
	return c.SchemaVersion == 2 && c.Started && !c.CheckedAt.IsZero() && c.Reason == "" &&
		c.SHA256 == e.SHA256 && c.OS == e.OS && c.Arch == e.Arch && c.TreeSHA256 == e.TreeSHA256 &&
		isolation != "" && c.Isolation == isolation
}

// DesktopIsolation identifies the native checker accepted for an OS.
// Unsupported or emulated launches never qualify a desktop release.
func DesktopIsolation(system string) string {
	switch system {
	case "linux":
		return "linux-bwrap-v1"
	case "windows":
		return "windows-sandbox-v1"
	default:
		return ""
	}
}
