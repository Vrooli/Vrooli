package recordings

import (
	"strings"
	"testing"
)

func TestSelectedTabPathsContainOnlyBoundedStructuralSegments(t *testing.T) {
	for _, path := range []string{"body", "body>:nth-child(1)", "body" + strings.Repeat(">:nth-child(99999)", 24)} {
		if !SafeSelector(path) {
			t.Errorf("refused structural path %s", path)
		}
	}
	for _, path := range []string{"body>:nth-child(0)", "body>:nth-child(001)", "body>:nth-child(100000)", "body>:nth-child(3)[name=secret]", "html>:nth-child(3)", "body >:nth-child(1)", "body" + strings.Repeat(">:nth-child(1)", 25)} {
		if SafeSelector(path) {
			t.Errorf("accepted invalid selector %s", path)
		}
	}
}
