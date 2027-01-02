//go:build rehearsal && linux

package rehearsal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// standIns are the programs this binary plays when it is started under their
// name. Each one is something the box cannot have for real.
var standIns = map[string]func(args []string) int{"systemctl": systemctl, "loginctl": loginctl, "vrooli": vrooli}

// passphrase opens the credential stores in the box. A real computer's opens
// by itself, or its Bridge agent hands the passphrase over.
const passphrase = "rehearsal"

func storeAt(home string) (*credentialauthority.Authority, error) {
	return credentialauthority.OpenEncryptedFile(filepath.Join(home, ".vrooli", "secrets.enc.json"), passphrase)
}

func complain(err error) int {
	fmt.Fprintln(os.Stderr, err)
	return 1
}

// vrooli answers what Bridge's agent asks the vrooli command: is the store
// open, put, read or delete one key in it, start System Monitor, and which apps
// there are.
func vrooli(args []string) int {
	line := strings.Join(args, " ")
	if strings.HasPrefix(line, "credentials store status") {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"initialized": true, "unlocked": true, "unattended": map[string]any{"enabled": true, "key_store": "tpm2"}})
		return 0
	}
	if line == "scenario start system-monitor" {
		// The town sees the request and starts the real one.
		home := os.Getenv("HOME")
		if raw, err := os.ReadFile(filepath.Join(home, monitorFails)); err == nil {
			if left, _ := strconv.Atoi(string(raw)); left != 0 {
				if left > 0 {
					err = os.WriteFile(filepath.Join(home, monitorFails), []byte(strconv.Itoa(left-1)), 0o600)
				}
				return complain(errors.Join(errors.New("System Monitor could not be started"), err))
			}
		}
		if err := os.WriteFile(filepath.Join(home, monitorWanted), nil, 0o600); err != nil {
			return complain(err)
		}
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(home, monitorRuns)); err == nil {
				return 0
			}
		}
		return complain(errors.New("System Monitor did not start"))
	}
	if line == "scenario list --json" {
		apps := []map[string]string{}
		if state := monitorState(os.Getenv("HOME")); state != "" {
			apps = append(apps, map[string]string{"name": "system-monitor", "status": state})
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"scenarios": apps})
		return 0
	}
	flags := map[string]string{}
	for i := 0; i+1 < len(args); i++ {
		if name, ok := strings.CutPrefix(args[i], "--"); ok {
			flags[name] = args[i+1]
		}
	}
	store, err := storeAt(os.Getenv("HOME"))
	if err != nil {
		return complain(err)
	}
	identity, err := credentialauthority.ParseIdentity(flags["identity"])
	if err != nil {
		return complain(fmt.Errorf("vrooli %s: %w", line, err))
	}
	switch {
	case strings.HasPrefix(line, "credentials provision"):
		value, readErr := io.ReadAll(os.Stdin)
		if err = readErr; err == nil {
			err = store.Put(identity, flags["field"], string(value))
		}
	case strings.HasPrefix(line, "credentials resolve"):
		var value string
		if value, err = store.Resolve(identity, flags["field"]); err == nil {
			fmt.Println(value)
		}
	case strings.HasPrefix(line, "credentials delete"):
		err = store.Delete(identity, flags["field"])
	default:
		err = fmt.Errorf("vrooli %s is not part of the rehearsal", line)
	}
	if err != nil {
		return complain(err)
	}
	return 0
}

// monitorState is what one computer's list of apps says about its System
// Monitor: nothing when it never had one. An app that is there and does not run
// is "available", also when it ran before.
func monitorState(home string) string {
	raw, err := os.ReadFile(filepath.Join(home, monitorRuns))
	if err != nil {
		return ""
	}
	var peer struct {
		PID int `json:"owner_pid"`
	}
	if json.Unmarshal(raw, &peer) == nil && peer.PID > 0 && syscall.Kill(peer.PID, 0) == nil {
		return "running"
	}
	return "available"
}

// loginctl lets services start before anybody signs in. There is no sign-in
// here, so that is already so.
func loginctl(args []string) int {
	if len(args) != 1 || args[0] != "enable-linger" {
		return complain(fmt.Errorf("loginctl %v is not part of the rehearsal", args))
	}
	return 0
}

// systemctl starts and ends the one program a person's service manager would
// run. It remembers the process beside the unit file.
func systemctl(args []string) int {
	if len(args) < 2 || args[0] != "--user" {
		return complain(fmt.Errorf("systemctl %v is not part of the rehearsal", args))
	}
	units := filepath.Join(os.Getenv("HOME"), ".config", "systemd", "user")
	verb, unit := args[1], ""
	for _, a := range args[2:] {
		if strings.HasSuffix(a, ".service") {
			unit = filepath.Join(units, a)
		}
	}
	running := func() int {
		raw, _ := os.ReadFile(unit + ".pid")
		pid, _ := strconv.Atoi(string(raw))
		if state, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); pid == 0 || err != nil || strings.Contains(string(state), ") Z ") {
			return 0
		}
		return pid
	}
	end := func() {
		if pid := running(); pid != 0 {
			_ = syscall.Kill(pid, syscall.SIGTERM)
			for range 50 {
				if running() == 0 {
					break
				}
				pause()
			}
		}
		_ = os.Remove(unit + ".pid")
	}
	switch verb {
	case "daemon-reload", "enable":
	case "disable":
		end()
	case "show":
		pid, active := running(), "inactive"
		if pid != 0 {
			active = "active"
		}
		fmt.Printf("LoadState=loaded\nActiveState=%s\nUnitFileState=enabled\nMainPID=%d\n", active, pid)
	case "restart":
		end()
		raw, err := os.ReadFile(unit)
		if err != nil {
			return complain(err)
		}
		var command []string
		for text := range strings.Lines(string(raw)) {
			if line, ok := strings.CutPrefix(strings.TrimSpace(text), "ExecStart="); ok {
				for _, word := range strings.Fields(line) {
					command = append(command, strings.Trim(word, `"`))
				}
			}
		}
		if len(command) == 0 {
			return complain(fmt.Errorf("%s starts nothing", unit))
		}
		log, err := os.OpenFile(unit+".log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return complain(err)
		}
		// Rounds are shorter than a person would wait for.
		run := exec.Command(command[0], append(command[1:], "-every", "1s", "-grace", "3s")...)
		run.Stdout, run.Stderr, run.SysProcAttr = log, log, &syscall.SysProcAttr{Setsid: true}
		// The unlock socket at the usual home belongs to the agent, which has no
		// passphrase to give: nobody has set this computer up through Bridge.
		run.Env = append(os.Environ(), "HOME="+os.Getenv("HOME")+"/unlock", "VROOLI_HOME="+os.Getenv("HOME")+"/.vrooli")
		if err := run.Start(); err != nil {
			return complain(err)
		}
		if err := os.WriteFile(unit+".pid", []byte(strconv.Itoa(run.Process.Pid)), 0o600); err != nil {
			return complain(err)
		}
	default:
		return complain(fmt.Errorf("systemctl %s is not part of the rehearsal", verb))
	}
	return 0
}
