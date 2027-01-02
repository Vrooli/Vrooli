package rehearsals

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInspectExport(t *testing.T) {
	const example = `{"nodes":[{"type":"private","credentials":{"private":"private"},"parameters":{"headers":[{"name":"Authorization","value":"private"}]}}],"connections":{}}`
	report := InspectExport([]byte(example))
	out, _ := json.Marshal(report)
	if !report.Supported || report.Nodes != 1 || report.SensitiveFields != 1 || report.ReviewPairs != 1 || strings.Contains(string(out), "private") {
		t.Fatal(string(out))
	}
	for _, s := range []string{"null", "{}", "invalid", `{"nodes":[null],"connections":{}}`, strings.Repeat(" ", maxWorkflowBytes) + example} {
		if InspectExport([]byte(s)).Supported {
			t.Fatal("accepted unsupported input")
		}
	}
}
