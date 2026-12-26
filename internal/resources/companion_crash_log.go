package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
)

func readCompanionPID(pidPath string) (int, bool) {
	data, err := os.ReadFile(pidPath)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func companionAttemptsPath(dir, name string) string {
	return filepath.Join(dir, name+".attempts")
}

func companionFailedPath(dir, name string) string {
	return filepath.Join(dir, name+".failed")
}

func recordCompanionCrashAttempt(dir, name string, recoveryAttempts int) error {
	if recoveryAttempts <= 0 {
		return nil
	}
	now := time.Now()
	attempts := recentCompanionAttempts(companionAttemptsPath(dir, name), now)
	if len(attempts) >= recoveryAttempts {
		message := fmt.Sprintf("crash-loop cap reached: %d respawn attempts within %s", recoveryAttempts, companionCrashWindow)
		if err := os.WriteFile(companionFailedPath(dir, name), []byte(message), tuning.PermFile); err != nil {
			return err
		}
		appendCompanionLog(dir, name, "companion supervisor: "+message+"\n")
		return fmt.Errorf("%s", message)
	}
	attempts = append(attempts, now)
	return writeCompanionAttempts(companionAttemptsPath(dir, name), attempts)
}

func recentCompanionAttempts(path string, now time.Time) []time.Time {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	cutoff := now.Add(-companionCrashWindow)
	lines := strings.Split(string(data), "\n")
	attempts := make([]time.Time, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		unixNano, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
		if err != nil {
			continue
		}
		at := time.Unix(0, unixNano)
		if at.After(cutoff) {
			attempts = append(attempts, at)
		}
	}
	return attempts
}

func writeCompanionAttempts(path string, attempts []time.Time) error {
	lines := make([]string, 0, len(attempts))
	for _, at := range attempts {
		lines = append(lines, strconv.FormatInt(at.UnixNano(), 10))
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), tuning.PermFile)
}

func readCompanionFailure(dir, name string) (bool, string) {
	data, err := os.ReadFile(companionFailedPath(dir, name))
	if err != nil {
		return false, ""
	}
	return true, strings.TrimSpace(string(data))
}

func clearCompanionCrashState(dir, name string) {
	clearCompanionFailure(dir, name)
	_ = os.Remove(companionAttemptsPath(dir, name))
}

func clearCompanionFailure(dir, name string) {
	_ = os.Remove(companionFailedPath(dir, name))
}

func appendCompanionLog(dir, name, line string) {
	logPath := filepath.Join(dir, name+".log")
	maxBytes := tuning.CompanionLogMaxBytes()
	if info, err := os.Stat(logPath); err == nil && info.Size() >= maxBytes {
		rotated := logPath + ".1"
		_ = os.Remove(rotated)
		if err := os.Rename(logPath, rotated); err == nil {
			boundCompanionLog(rotated, maxBytes)
		}
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, tuning.PermFile)
	if err != nil {
		return
	}
	defer logf.Close()
	_, _ = logf.WriteString(line)
}

// boundCompanionLog keeps the newest complete lines in a retained log. This
// matters when the cap is introduced after an old companion has already
// produced an oversized file: rotation must bound the retained artifact too.
func boundCompanionLog(path string, maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil || int64(len(data)) <= maxBytes {
		return
	}
	data = data[len(data)-int(maxBytes):]
	if cut := strings.IndexByte(string(data), '\n'); cut >= 0 && cut+1 < len(data) {
		data = data[cut+1:]
	}
	_ = os.WriteFile(path, data, tuning.PermFile)
}
