package nodestate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCurrentAgentStatusBindsProcessAndExecutable(t *testing.T) {
	dir := t.TempDir()
	writer := NewWriter(dir, "node", "https://cp.example")
	if err := writer.CaptureExecutable(); err != nil {
		t.Fatal(err)
	}
	if err := writer.Connected(); err != nil {
		t.Fatal(err)
	}
	status, err := Read(dir)
	if err != nil || status.PID != os.Getpid() || len(status.AgentSHA256) != 64 {
		t.Fatalf("missing process or build identity: %v", err)
	}
}

func TestWriterRecordsConnectedAndDisconnectedTransitions(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1_700_000_000, 0).UTC()
	writer := NewWriter(dir, "node-1", "http://cp.test").WithClock(func() time.Time { return now })

	if err := writer.Set(StateStarting, ""); err != nil {
		t.Fatalf("Set starting: %v", err)
	}
	status, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if status.Version != StatusVersion || status.State != StateStarting || status.NodeID != "node-1" {
		t.Fatalf("starting status = %+v", status)
	}

	now = now.Add(15 * time.Second)
	if err := writer.Connected(); err != nil {
		t.Fatalf("Connected: %v", err)
	}
	status, err = Read(dir)
	if err != nil {
		t.Fatalf("Read connected: %v", err)
	}
	if status.State != StateConnected || status.UpdatedUnix != now.Unix() || status.LastConnectedAt == "" {
		t.Fatalf("connected status = %+v", status)
	}
	if info, err := os.Stat(FilePath(dir)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("status permissions = %v, err=%v", info, err)
	}

	now = now.Add(5 * time.Second)
	if err := writer.Disconnected("dial failed"); err != nil {
		t.Fatalf("Disconnected: %v", err)
	}
	status, err = Read(dir)
	if err != nil {
		t.Fatalf("Read disconnected: %v", err)
	}
	if status.State != StateDisconnected || status.Detail != "dial failed" || status.LastConnectedAt == "" {
		t.Fatalf("disconnected status = %+v", status)
	}
}

func TestWriteBoundsDetailAndNeverWritesTempFilesAsStatus(t *testing.T) {
	dir := t.TempDir()
	status := Status{State: StateDisconnected, Detail: "token=secretish\n" + strings.Repeat("x", 400)}
	if err := Write(dir, status, time.Unix(1_700_000_000, 0)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if strings.Contains(got.Detail, "\n") || len(got.Detail) > maxDetailLength {
		t.Fatalf("detail was not normalized/bounded: %q", got.Detail)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != FileName {
		t.Fatalf("state dir entries = %v, want only %s", entries, FileName)
	}
	if err := Write(dir, Status{State: StateConnected}, time.Unix(1_700_000_010, 0)); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir after replacement: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != FileName {
		t.Fatalf("replacement left state dir entries = %v, want only %s", entries, FileName)
	}
}

func TestDefaultStateDirMatchesAgentAndBootstrapLayout(t *testing.T) {
	lookup := func(key string) string {
		if key == "XDG_STATE_HOME" {
			return "/x/state"
		}
		return ""
	}
	if got, want := DefaultStateDir("linux", "/home/u", lookup), filepath.Join("/x/state", "vrooli-bridge-agent"); got != want {
		t.Fatalf("linux state dir = %q, want %q", got, want)
	}
	if got, want := DefaultStateDir("darwin", "/Users/u", func(string) string { return "" }), filepath.Join("/Users/u", ".local", "state", "vrooli-bridge-agent"); got != want {
		t.Fatalf("darwin state dir = %q, want %q", got, want)
	}
	winLookup := func(key string) string {
		if key == "LOCALAPPDATA" {
			return `C:\Users\u\AppData\Local`
		}
		return ""
	}
	if got, want := DefaultStateDir("windows", `C:\Users\u`, winLookup), filepath.Join(`C:\Users\u\AppData\Local`, "Vrooli", "Bridge", "agent"); got != want {
		t.Fatalf("windows state dir = %q, want %q", got, want)
	}
}

func TestStatePathHelpersShareTheAgentLayout(t *testing.T) {
	dir := "/state/agent"
	if got := CredentialPath(dir); got != filepath.Join(dir, CredentialFileName) {
		t.Fatalf("CredentialPath = %q", got)
	}
	if got := ControlPlaneKeyPath(dir); got != filepath.Join(dir, ControlPlaneKeyFileName) {
		t.Fatalf("ControlPlaneKeyPath = %q", got)
	}
	if got := NodeIDPath(dir); got != filepath.Join(dir, NodeIDFileName) {
		t.Fatalf("NodeIDPath = %q", got)
	}
	if got := BootstrapDir(dir); got != filepath.Join(dir, BootstrapDirName) {
		t.Fatalf("BootstrapDir = %q", got)
	}
	if got := EncryptionKeyPath(dir); got != filepath.Join(dir, EncryptionKeyFileName) {
		t.Fatalf("EncryptionKeyPath = %q", got)
	}
	if got := CredentialGrantsPath(dir); got != filepath.Join(dir, CredentialGrantsFileName) {
		t.Fatalf("CredentialGrantsPath = %q", got)
	}
	if got := StdoutLogPath(dir); got != filepath.Join(dir, StdoutLogFileName) {
		t.Fatalf("StdoutLogPath = %q", got)
	}
	if got := StderrLogPath(dir); got != filepath.Join(dir, StderrLogFileName) {
		t.Fatalf("StderrLogPath = %q", got)
	}
	if got := ArtifactsDir(dir); got != filepath.Join(dir, ArtifactsDirName) {
		t.Fatalf("ArtifactsDir = %q", got)
	}
	if got, want := OnboardingArtifactsDir("linux", "/home/u", ""), filepath.Join("/home/u", ".local", "lib", "vrooli-bridge", "bootstrap"); got != want {
		t.Fatalf("OnboardingArtifactsDir(linux) = %q, want %q", got, want)
	}
	if got, want := OnboardingArtifactsDir("windows", `C:\Users\u`, ""), filepath.Join(`C:\Users\u`, "AppData", "Local", "Vrooli", "Bridge", "bootstrap"); got != want {
		t.Fatalf("OnboardingArtifactsDir(windows) = %q, want %q", got, want)
	}
}

func TestRuntimePathHelpersShareLayout(t *testing.T) {
	home := "/home/u"
	if got, want := RuntimeDir(home), filepath.Join(home, ".vrooli"); got != want {
		t.Fatalf("RuntimeDir = %q, want %q", got, want)
	}
	if got, want := RuntimeBinDir(home), filepath.Join(home, ".vrooli", "bin"); got != want {
		t.Fatalf("RuntimeBinDir = %q, want %q", got, want)
	}
	if got, want := LocalBinDir(home), filepath.Join(home, ".local", "bin"); got != want {
		t.Fatalf("LocalBinDir = %q, want %q", got, want)
	}
	if got, want := LogsDir(home), filepath.Join(home, ".vrooli", "logs"); got != want {
		t.Fatalf("LogsDir = %q, want %q", got, want)
	}
	if got, want := RuntimeArtifactsDir(home), filepath.Join(home, ".vrooli", "artifacts"); got != want {
		t.Fatalf("RuntimeArtifactsDir = %q, want %q", got, want)
	}
	if got, want := IdentityDir(home), filepath.Join(home, ".vrooli", "identity"); got != want {
		t.Fatalf("IdentityDir = %q, want %q", got, want)
	}
	if got, want := BreakGlassDir(home), filepath.Join(home, ".vrooli", "identity", "break-glass"); got != want {
		t.Fatalf("BreakGlassDir = %q, want %q", got, want)
	}
}
