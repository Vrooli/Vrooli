package nodebootstrap

import (
	"context"
	"debug/pe"
	"os"
	"path/filepath"
	"strings"

	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// Use the authenticated Bridge payload without requiring a toolchain on
// prebuilt Windows nodes. Verify before replacing a previous installation.
// No task, listener, permission prompt or sharing session starts here.
func (e *Engine) installWindowsCompanion(ctx context.Context) (stepResult, error) {
	dir := nodebundle.RuntimeBinDir(e.home)
	destination := filepath.Join(dir, nodebundle.WindowsCompanion)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return stepResult{}, failf(1, "create companion directory: %v", err)
	}
	tmp, err := os.CreateTemp(dir, ".device-control-companion-*.exe")
	if err != nil {
		return stepResult{}, failf(1, "stage Windows desktop companion: %v", err)
	}
	name := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(name)
	if e.prebuilt {
		src := filepath.Join(filepath.Dir(e.opts.VrooliBin), nodebundle.WindowsCompanion)
		if e.prebuiltFingerprint == "" || strings.TrimSpace(readFileString(src+nodebundle.SidecarSuffix)) != e.prebuiltFingerprint {
			return stepResult{}, failf(1, "Windows desktop companion fingerprint does not match this node bundle")
		}
		if err := copyFile(src, name, 0700); err != nil {
			return stepResult{}, failf(1, "stage Windows desktop companion: %v", err)
		}
	} else {
		result, err := e.runCombined(ctx, "go", []string{"build", "-trimpath", "-o", name, "./cmd/desktop-companion"}, filepath.Join(e.opts.CheckoutDir, "scenarios", "device-control", "api"), []string{"GOWORK=off", "CGO_ENABLED=0"}, nil)
		e.writeLog(result)
		if err != nil || result.ExitCode != 0 {
			return stepResult{}, failf(1, "Windows desktop companion build failed")
		}
	}
	if !windowsCompanionExecutable(name, e.goarch) {
		return stepResult{}, failf(1, "Windows desktop companion is not an executable for %s", e.goarch)
	}
	if err := os.Rename(name, destination); err != nil {
		return stepResult{}, failf(1, "close the Windows desktop companion and retry installation: %v", err)
	}
	e.companionBin = destination
	return ok("Windows desktop companion installed at " + destination), nil
}
func windowsCompanionExecutable(path, arch string) bool {
	f, err := pe.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	_, is64 := f.OptionalHeader.(*pe.OptionalHeader64)
	machine := map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64}[arch]
	return is64 && machine != 0 && f.Machine == machine && f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0 && f.Characteristics&pe.IMAGE_FILE_DLL == 0
}
