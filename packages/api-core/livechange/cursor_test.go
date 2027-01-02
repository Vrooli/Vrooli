package livechange

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestScopedCursorDoesNotDiscloseIdentity(t *testing.T) {
	const scope = "private workspace"
	const old = "lc1.revision"
	value := ScopedCursor(scope, old)
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, cursorPrefix))
	if err != nil || len(decoded) != 32 || bytes.Contains(decoded, []byte(scope)) || bytes.Contains(decoded, []byte(old)) {
		t.Fatal("expected a fixed-size opaque revision")
	}
	if value != ScopedCursor(scope, old) || value == ScopedCursor(scope, "lc1.new") || value == ScopedCursor(scope+"l", old[1:]) || value == ScopedCursor("other", old) {
		t.Fatal("scope and revision must change independently")
	}
}
