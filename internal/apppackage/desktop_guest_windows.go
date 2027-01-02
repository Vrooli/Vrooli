package apppackage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/parentlifetime"
	"github.com/vrooli/binaryfetch"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/config"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"golang.org/x/sys/windows"
)

// WindowsGuest is the no-arguments entry point of the copy in the read-only
// Sandbox mapping. This executable never starts a package in the host profile.
func WindowsGuest() (int, bool) {
	self, err := os.Executable()
	if err != nil || !strings.EqualFold(self, filepath.Join(guestInput, guestProgram)) {
		return 0, false
	}
	if !isolatedGuest() {
		return guestExitIsolation, true
	}
	var spec sandboxInput
	if readStageJSON(filepath.Join(guestInput, guestReceipt), &spec) != nil ||
		spec.Challenge < 0x4000 || spec.Challenge > 0x7fff || !strings.HasPrefix(spec.Canary, "unshared-") ||
		!filepath.IsLocal(spec.Canary) || filepath.Base(spec.Canary) != spec.Canary {
		return guestExitReceipt, true
	}
	// A writable input or an exposed sibling is a failed containment check.
	for _, root := range []string{guestInput, filepath.Dir(guestInput)} {
		if _, err := os.Lstat(filepath.Join(root, spec.Canary)); !errors.Is(err, os.ErrNotExist) {
			return guestExitCanary, true
		}
	}
	entries, err := os.ReadDir(guestInput)
	if err != nil || len(entries) != 3 {
		return guestExitInput, true
	}
	probe := filepath.Join(guestInput, "write-"+rand.Text())
	if f, err := os.OpenFile(probe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600); err == nil {
		f.Close()
		os.Remove(probe)
		return guestExitWritable, true
	} else if !errors.Is(err, os.ErrPermission) && !errors.Is(err, windows.ERROR_WRITE_PROTECT) {
		return guestExitWriteProbe, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := probeWindowsApp(ctx, filepath.Join(guestInput, "app"), spec.Entry); err != nil {
		var failure *guestExitError
		if errors.As(err, &failure) {
			return failure.code, true
		}
		return guestExitUnclassified, true
	}
	return spec.Challenge, true
}

func isolatedGuest() bool {
	principal, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	name, _, _, err := principal.User.Sid.LookupAccount("")
	if err != nil || !strings.EqualFold(name, "WDAGUtilityAccount") {
		return false
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, item := range interfaces {
		if item.Flags&net.FlagUp != 0 && item.Flags&net.FlagLoopback == 0 {
			return false
		}
	}
	for _, key := range []string{"VROOLI_AUTH_LOCAL_TOKEN_FILE", "VROOLI_RUNTIME_URL", "VROOLI_ROOT", "VROOLI_HOME"} {
		if os.Getenv(key) != "" {
			return false
		}
	}
	return true
}

// probeWindowsApp is called only inside the isolated worker. The trial itself
// has a separate private profile, a synthetic per-child proof and no PATH,
// parent environment, service token or install credential.
func probeWindowsApp(ctx context.Context, tree string, e component.Entry) error {
	if e.ValidateStagedApp() != nil || e.Desktop == nil || e.OS != "windows" || e.Arch != runtime.GOARCH {
		return failGuest(guestExitStage, errors.New("invalid desktop stage"))
	}
	got, err := binaryfetch.TreeDigestContext(ctx, tree)
	if err != nil {
		return failGuest(guestExitTree, err)
	}
	if got != e.TreeSHA256 {
		return failGuest(guestExitTree, errors.New("mapped tree digest mismatch"))
	}
	if err := e.VerifyAppTree(tree); err != nil {
		return failGuest(guestExitTree, err)
	}
	home := filepath.Join(os.TempDir(), "trial-"+rand.Text())
	if err := config.EnsurePrivateDirectory(home, config.PrivatePathPolicy{}); err != nil {
		return failGuest(guestExitProfileDirectory, err)
	}
	defer os.RemoveAll(home)
	proof := rand.Text()
	proofFile := filepath.Join(home, "app.proof")
	if err := config.WritePrivateFileDurable(proofFile, []byte(proof), 0600, config.PrivatePathPolicy{}); err != nil {
		return failGuest(guestExitProfileProof, err)
	}
	bin := filepath.Join(tree, filepath.FromSlash(e.Desktop.Binary))
	a := component.DesktopApp{Path: tree, Binary: bin, DataDir: filepath.Join(home, "data"), ArchiveSHA256: e.SHA256}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return failGuest(guestExitStartup, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	system, err := windows.GetWindowsDirectory()
	if err != nil {
		return failGuest(guestExitStartup, err)
	}
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = filepath.Dir(bin)
	cmd.SysProcAttr = platform.DetachedProcessAttrs()
	cmd.Env = append(a.Environment(e.ID, home, proofFile, port), "SystemRoot="+system, "TEMP="+home, "TMP="+home, "APPDATA="+home, "LOCALAPPDATA="+home)
	stop, err := parentlifetime.Attach(cmd)
	if err != nil || stop == nil {
		return failGuest(guestExitLifetime, errors.New("missing supervisor lifetime pipe"))
	}
	defer stop.Close()
	if err := cmd.Start(); err != nil {
		return failGuest(guestExitStartup, err)
	}
	release, err := platform.AssignProcessContainment(cmd.Process)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return failGuest(guestExitContainment, err)
	}
	defer release()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	finished := false
	defer func() {
		if !finished {
			_ = cmd.Process.Kill()
			<-done
		}
	}()
	address := fmt.Sprintf("http://127.0.0.1:%d%s", port, e.Desktop.Health)
	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	status := func(token string) int {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return -1
		}
		if token != "" {
			req.Header.Set("X-Vrooli-Desktop-App-Token", token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	code := status("")
	for code == 0 {
		select {
		case <-ctx.Done():
			return failGuest(guestExitTimeout, ctx.Err())
		case <-done:
			finished = true
			return failGuest(guestExitEarlyExit, errors.New("packaged API stopped before readiness"))
		case <-time.After(100 * time.Millisecond):
			code = status("")
		}
	}
	if code != http.StatusUnauthorized || status("invalid") != http.StatusUnauthorized {
		return failGuest(guestExitHealthNegative, errors.New("unauthenticated API denial check failed"))
	}
	if status(proof) != http.StatusOK {
		return failGuest(guestExitHealthPrivate, errors.New("authenticated private API health check failed"))
	}
	if err := stop.Close(); err != nil {
		return failGuest(guestExitShutdownRequest, err)
	}
	select {
	case err := <-done:
		finished = true
		if err != nil {
			return failGuest(guestExitShutdownExit, err)
		}
	case <-time.After(15 * time.Second):
		return failGuest(guestExitShutdownDeadline, errors.New("shutdown deadline exceeded"))
	case <-ctx.Done():
		return failGuest(guestExitTimeout, ctx.Err())
	}
	if status(proof) != 0 {
		return failGuest(guestExitPostShutdown, errors.New("packaged API continued after shutdown"))
	}
	if err := ctx.Err(); err != nil {
		return failGuest(guestExitTimeout, err)
	}
	return nil
}
