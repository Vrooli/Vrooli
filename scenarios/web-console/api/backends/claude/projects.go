package claude

import (
	"os"
	"path/filepath"
	"strconv"
	"unicode/utf16"
)

// ProjectsRoot honors the active CLI profile without redirecting an explicit
// archive lookup for another home into the current user's profile.
func ProjectsRoot(home string) string {
	if config := os.Getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(config) {
		if current, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == filepath.Clean(current) {
			return filepath.Join(config, "projects")
		}
	}
	return filepath.Join(home, ".claude", "projects")
}

// ProjectKey matches Claude Code's JavaScript path encoding. Non-ASCII
// characters consume one dash per UTF-16 code unit. Long keys use the first
// 200 units plus the absolute signed 32-bit hash of the original path.
func ProjectKey(cwd string) string {
	units := utf16.Encode([]rune(filepath.Clean(cwd)))
	const limit = 200
	key := make([]byte, min(len(units), limit))
	var hash int32
	for i, c := range units {
		hash = 31*hash + int32(c)
		if i >= limit {
			continue
		}
		if ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z') || ('0' <= c && c <= '9') {
			key[i] = byte(c)
		} else {
			key[i] = '-'
		}
	}
	if len(units) <= limit {
		return string(key)
	}
	magnitude := int64(hash)
	if magnitude < 0 {
		magnitude = -magnitude
	}
	return string(key) + "-" + strconv.FormatInt(magnitude, 36)
}
