package dochealth

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

func scanAbsolutePath(file, line, trim string, lineNum int, cfg effective, findings *[]Finding, summary *fileMetrics) {
	scanLine := lineForAbsolutePathScan(line, lineNum)
	var absMatch string
	for _, pattern := range []*regexp.Regexp{absUnixPathPattern, absWindowsPathPattern} {
		for _, match := range pattern.FindAllStringIndex(scanLine, -1) {
			if !hasFilesystemPathBoundary(scanLine, match[0]) {
				continue
			}
			absMatch = scanLine[match[0]:match[1]]
			break
		}
		if absMatch != "" {
			break
		}
	}
	if absMatch == "" {
		return
	}
	summary.AbsoluteHits++
	if allowedPrefix(absMatch, cfg.pathAllow) {
		return
	}
	summary.AbsoluteFailures++
	*findings = append(*findings, Finding{
		Code:     "absolute_path",
		Severity: SeverityFailure,
		Message:  fmt.Sprintf("%s:%d contains absolute filesystem path", file, lineNum),
		Path:     file,
		Line:     lineNum,
		Target:   absMatch,
	})
	_ = trim
}

// hasFilesystemPathBoundary avoids treating URL path components and slash-
// separated prose such as "local/private/link-local" as absolute filesystem
// paths. Real paths normally begin at the line start or after whitespace or
// lightweight punctuation.
func hasFilesystemPathBoundary(line string, start int) bool {
	if start == 0 {
		return true
	}
	previous := rune(line[start-1])
	return unicode.IsSpace(previous) || strings.ContainsRune("`\"'([{:=,;|", previous)
}
