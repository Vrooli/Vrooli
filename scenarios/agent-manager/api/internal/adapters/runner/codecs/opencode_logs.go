package codecs

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent-manager/internal/adapters/runner/opencodearchive"
)

// =============================================================================
// Log-file fallback for missing error messages
// =============================================================================

// resolveOpenCodeLogError tails the most recent OpenCode log file and
// extracts the most recent "message":"..." line. Used by PostClassify
// when the wrapper exits with just an exit-status string.
func resolveOpenCodeLogError() string {
	return resolveOpenCodeLogErrorInDir(openCodeLogDir())
}

func resolveOpenCodeLogErrorInDir(logDir string) string {
	if logDir == "" {
		return ""
	}
	latest, err := newestFile(logDir, "*.log")
	if err != nil || latest == "" {
		return ""
	}
	tail, err := tailFile(latest, 64*1024)
	if err != nil || tail == "" {
		return ""
	}
	return extractErrorMessage(tail)
}

// openCodeLogDir resolves the directory raw opencode writes its log files
// to. opencode honours XDG_DATA_HOME and otherwise defaults to
// ~/.local/share/opencode/log. Managed launches resolve the request overrides
// through openCodeLogDirForEnv and retain the result on their private state.
func openCodeLogDir() string {
	return openCodeLogDirForEnv(nil)
}

func openCodeLogDirForEnv(env map[string]string) string {
	root := opencodearchive.DataDirectoryForEnv(env)
	if root == "" {
		return ""
	}
	return filepath.Join(root, "log")
}

func newestFile(dir, pattern string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(matches) == 0 {
		return "", err
	}
	sort.Slice(matches, func(i, j int) bool {
		infoI, errI := os.Stat(matches[i])
		infoJ, errJ := os.Stat(matches[j])
		if errI != nil || errJ != nil {
			return matches[i] > matches[j]
		}
		return infoI.ModTime().After(infoJ.ModTime())
	})
	return matches[0], nil
}

func tailFile(path string, maxBytes int64) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return "", err
	}
	size := stat.Size()
	if size <= 0 {
		return "", nil
	}
	offset := size - maxBytes
	if offset < 0 {
		offset = 0
	}
	buf := make([]byte, size-offset)
	if _, err := file.ReadAt(buf, offset); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return string(buf), nil
}

func extractErrorMessage(logs string) string {
	const messageKey = `"message":"`
	idx := strings.LastIndex(logs, messageKey)
	if idx == -1 {
		return ""
	}
	start := idx + len(messageKey)
	end := start
	for end < len(logs) {
		if logs[end] == '"' && logs[end-1] != '\\' {
			break
		}
		end++
	}
	if end <= start || end >= len(logs) {
		return ""
	}
	raw := `"` + logs[start:end] + `"`
	var decoded string
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return ""
	}
	return strings.TrimSpace(decoded)
}

// Compile-time interface checks.
var (
	_ Codec = (*OpenCode)(nil)
	_ State = (*opencodeState)(nil)
)
