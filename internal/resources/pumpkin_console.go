package resources

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const pumpkinResourceName = "pumpkin"
const managedConsoleFIFO = "console.fifo"

// SendPumpkinCommand submits one line to the native console of the locally
// managed server. A successful submission does not imply command success.
func SendPumpkinCommand(command string) error {
	command = strings.TrimSpace(command)
	if command == "" || len(command) > 4095 || strings.ContainsAny(command, "\x00\r\n") {
		return fmt.Errorf("provide one console command of at most 4095 bytes")
	}
	supervisor, _, err := managedServiceSupervisorFor(pumpkinResourceName)
	if err != nil {
		return err
	}
	_, running, err := supervisor.Status()
	if err != nil {
		return err
	}
	if !running {
		return fmt.Errorf("Pumpkin is stopped. Start it with vrooli resource start pumpkin")
	}
	return writeManagedConsole(filepath.Dir(supervisor.statePath), command+"\n")
}

// PumpkinPluginDirectory returns the directory used by the managed server's
// native WASM loader and the upstream package manager.
func PumpkinPluginDirectory() (string, error) {
	paths, err := resourceStoragePaths(pumpkinResourceName)
	if err != nil {
		return "", err
	}
	return filepath.Join(paths.ConfigDir, "plugins"), nil
}

const pumpkinLocalPluginTrustFile = "trusted-local-plugins.txt"

var pumpkinPluginName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// appendPumpkinPluginTrust renders opt-in unsigned-plugin names into
// Pumpkin's native per-plugin policy. Signing remains required by default.
func appendPumpkinPluginTrust(root, content string) (string, error) {
	path := filepath.Join(root, pumpkinLocalPluginTrustFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return content, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 || info.Size() > 4096 {
		return "", fmt.Errorf("%s must be a regular file of at most 4096 bytes without group or other write permission", pumpkinLocalPluginTrustFile)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	var result strings.Builder
	result.WriteString(content)
	seen := map[string]bool{}
	scanner := bufio.NewScanner(io.LimitReader(file, 4097))
	for scanner.Scan() {
		name := strings.TrimSpace(scanner.Text())
		if name == "" || strings.HasPrefix(name, "#") || seen[name] {
			continue
		}
		if !pumpkinPluginName.MatchString(name) {
			return "", fmt.Errorf("invalid Pumpkin plugin name %q in %s", name, pumpkinLocalPluginTrustFile)
		}
		seen[name] = true
		fmt.Fprintf(&result, "\n[plugins.overrides.%q]\nallow_unsigned = true\n", name)
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return result.String(), nil
}

// PumpkinCaptureExecutable returns the last supervised executable after
// checking it still matches the recorded installation digest.
func PumpkinCaptureExecutable() (string, error) {
	supervisor, _, err := managedServiceSupervisorFor(pumpkinResourceName)
	if err != nil {
		return "", err
	}
	state, _, err := supervisor.Status()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(state.ArtifactPath) || state.ArtifactSHA256 == "" {
		return "", fmt.Errorf("start Pumpkin once with vrooli resource start pumpkin to record the verified executable")
	}
	artifact := resourcedeployment.ServiceArtifact{Path: "server/pumpkin", Version: state.ArtifactVersion, SHA256: state.ArtifactSHA256}
	if err := artifact.VerifyFile(state.ArtifactPath); err != nil {
		return "", err
	}
	return state.ArtifactPath, nil
}
