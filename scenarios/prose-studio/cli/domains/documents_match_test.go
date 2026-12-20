package domains

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentMatchShowsScopeAndUnknown(t *testing.T) {
	for _, tc := range []struct{ data, want string }{
		{`{"score":0,"matched":[],"missing":[],"limitations":["Limited vocabulary."]}`, "fit is unknown"},
		{`{"score":50,"matched":["go"],"missing":["sql"],"limitations":["Limited vocabulary."]}`, "Recognized job skills mentioned 50%"},
	} {
		report := documentReport{Analysis: json.RawMessage(`{}`), Match: json.RawMessage(tc.data)}
		var out bytes.Buffer
		if err := report.print(&out); err != nil || !strings.Contains(out.String(), tc.want) || !strings.Contains(out.String(), "Limited vocabulary.") {
			t.Fatalf("bad result: %v, %s", err, out.String())
		}
	}
}
