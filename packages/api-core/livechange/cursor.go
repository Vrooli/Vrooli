package livechange

import (
	"crypto/sha256"
	"encoding/base64"
	"strconv"
)

const cursorPrefix = "lc1."

// ScopedCursor separates otherwise identical revisions in different datasets.
// The wire value is equality-only. Logs and history must not carry reversible
// encodings of workspace names, installation IDs, or activity counts.
func ScopedCursor(scope, revision string) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(len(scope)) + ":" + scope + revision))
	return cursorPrefix + base64.RawURLEncoding.EncodeToString(sum[:])
}

func encodeCursor(generation string, revision int64) string {
	return ScopedCursor(generation, strconv.FormatInt(revision, 10))
}
