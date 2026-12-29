package setup

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/projectapi"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
)

func buildAPILaunchSpec(root, home string, env []string, port int) (apiLaunchSpec, error) {
	logsDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyLogs)
	if err != nil {
		return apiLaunchSpec{}, err
	}
	installed, err := projectapi.Installed(home)
	if err != nil {
		return apiLaunchSpec{}, err
	}
	logFile := filepath.Join(logsDir, "vrooli-api.log")
	// The installed one belongs to the records it finds. The build folder keeps
	// what somebody built last, which may be weeks older or newer.
	for _, candidate := range []struct {
		command string
		args    []string
	}{
		{command: installed},
		{command: projectapi.Built(root)},
		{command: "go", args: []string{"run", "./cmd/vrooli-api"}},
	} {
		if candidate.command == "go" {
			if _, err := exec.LookPath("go"); err != nil {
				continue
			}
		} else if _, err := os.Stat(candidate.command); err != nil {
			continue
		}
		return apiLaunchSpec{
			Command: candidate.command,
			Args:    candidate.args,
			LogFile: logFile,
			Env:     env,
			Port:    port,
		}, nil
	}
	return apiLaunchSpec{}, fmt.Errorf("no project-level vrooli-api launcher found")
}

func startProjectAPI(root string, spec apiLaunchSpec, stdout, stderr io.Writer) error {
	if err := os.MkdirAll(filepath.Dir(spec.LogFile), tuning.PermDir); err != nil {
		return err
	}
	logFile, err := os.OpenFile(spec.LogFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, tuning.PermFile)
	if err != nil {
		return err
	}
	defer logFile.Close()

	cmd := shell.NewCommand(spec.Command, spec.Args...)
	cmd.Dir = root
	cmd.Env = spec.Env
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := startOwned(cmd, placeAPI); err != nil {
		return fmt.Errorf("start the vrooli-api: %w", err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		return fmt.Errorf("vrooli-api exited immediately: %w", errors.Join(err, errAPIEnded))
	case <-time.After(tuning.SetupFilesystemSettleDelay()):
		return nil
	}
}

// errAPIEnded gives an end without a failure a reason too.
var errAPIEnded = errors.New("see its log")

func waitForHTTPHealth(port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: tuning.SetupHTTPProbeTimeout()}
	url := fmt.Sprintf("http://127.0.0.1:%d/health", port)
	lastStatus := 0
	lastBody := ""
	var lastErr error
	for {
		response, err := client.Get(url)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
			response.Body.Close()
			if response.StatusCode >= 200 && response.StatusCode < 300 {
				return nil
			}
			lastStatus = response.StatusCode
			lastBody = strings.TrimSpace(string(body))
			lastErr = nil
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			if lastStatus != 0 {
				if lastBody != "" {
					return fmt.Errorf("vrooli-api failed health check on port %d after %s: last response HTTP %d: %s", port, timeout, lastStatus, lastBody)
				}
				return fmt.Errorf("vrooli-api failed health check on port %d after %s: last response HTTP %d", port, timeout, lastStatus)
			}
			if lastErr != nil {
				return fmt.Errorf("vrooli-api failed health check on port %d after %s: last probe error: %w", port, timeout, lastErr)
			}
			return fmt.Errorf("vrooli-api failed health check on port %d after %s without a response", port, timeout)
		}
		time.Sleep(tuning.SetupProgressPollInterval())
	}
}

func startOrchestrator(root, home string, stdout, stderr io.Writer) error {
	service := orchestrator.New(root, home, stdout, stderr)
	status, exists, err := service.Status("vrooli-orchestrator")
	if err == nil && exists && status.Processes > 0 {
		return nil
	}
	_, err = service.Start("vrooli-orchestrator", lifecycle.StartOptions{})
	return err
}
