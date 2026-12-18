package recordings

import (
	"strings"
	"testing"
)

func TestSelectedTabPathsContainOnlyBoundedStructuralSegments(t *testing.T) {
	for _, path := range []string{"input:only-of-type", "form:only-of-type > button:nth-of-type(1):nth-last-of-type(2)", "body", "body>:nth-child(1)", "body" + strings.Repeat(">:nth-child(99999)", 24)} {
		if !SafeSelector(path) {
			t.Errorf("refused structural path %s", path)
		}
	}
	for _, path := range []string{"button:only-of-type[name=private]", "button:nth-of-type(1):nth-last-of-type(0)", "body>:nth-child(0)", "body>:nth-child(001)", "body>:nth-child(100000)", "body>:nth-child(3)[name=secret]", "html>:nth-child(3)", "body >:nth-child(1)", "body" + strings.Repeat(">:nth-child(1)", 25)} {
		if SafeSelector(path) {
			t.Errorf("accepted invalid selector %s", path)
		}
	}
}
