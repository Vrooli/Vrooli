package windowsprior

import (
	"errors"
	"strings"
)

// normalizeWindowsPath validates a drive-local absolute Windows path and
// returns a canonical backslash form without a trailing separator. It never
// accepts UNC, relative, traversal, ADS, control or device-ambiguous paths.
// The allowRoot option is only for host-provided safety boundaries.
func normalizeWindowsPath(value string, allowRoot bool) (string, error) {
	if value == "" || value != strings.TrimSpace(value) || len(value) > 260 || strings.ContainsAny(value, "\x00\r\n") {
		return "", errors.New("path must be a bounded absolute drive-local path")
	}
	value = strings.ReplaceAll(value, "/", `\`)
	if len(value) < 3 || value[1] != ':' || !isDriveLetter(value[0]) || value[2] != '\\' {
		return "", errors.New("path must be a drive-local absolute path")
	}
	if strings.HasPrefix(value, `\\`) {
		return "", errors.New("UNC paths are refused")
	}
	rest := value[3:]
	if rest == "" {
		if allowRoot {
			return strings.ToUpper(value[:1]) + `:\`, nil
		}
		return "", errors.New("drive root is not an installation root")
	}
	if strings.HasSuffix(rest, `\`) {
		return "", errors.New("path must not have a trailing separator")
	}
	parts := strings.Split(rest, `\`)
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return "", errors.New("path contains an empty, traversal or oversized component")
		}
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "", errors.New("path component must not end in a dot or space")
		}
		for _, c := range part {
			if c < 0x20 || c == 0x7f || strings.ContainsRune(`<>:"|?*`, c) {
				return "", errors.New("path contains a forbidden character")
			}
		}
	}
	return strings.ToUpper(value[:1]) + `:` + `\` + strings.Join(parts, `\`), nil
}

func isDriveLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func windowsBase(value string) string {
	value = strings.ReplaceAll(value, "/", `\`)
	if index := strings.LastIndex(value, `\`); index >= 0 {
		return value[index+1:]
	}
	return value
}

func windowsJoin(root, child string) string {
	if strings.HasSuffix(root, `\`) {
		return root + child
	}
	return root + `\` + child
}

func sameWindowsPath(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, `\`), strings.TrimRight(b, `\`))
}

func pathWithin(parent, child string) bool {
	parent = strings.ToLower(strings.TrimRight(parent, `\`))
	child = strings.ToLower(strings.TrimRight(child, `\`))
	if parent == "" || child == "" {
		return false
	}
	if parent == child {
		return true
	}
	if strings.HasSuffix(parent, `:`) {
		return strings.HasPrefix(child, parent+`\`)
	}
	return strings.HasPrefix(child, parent+`\`)
}

func pathIsAncestorOrEqual(ancestor, candidate string) bool {
	return pathWithin(ancestor, candidate)
}
