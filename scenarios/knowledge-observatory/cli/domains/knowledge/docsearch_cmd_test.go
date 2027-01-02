package knowledge

import (
	"testing"

	"knowledge-observatory/cli/internal/support"
)

func TestParseSearchQueryAcceptsDocumentedFlags(t *testing.T) {
	req, err := parseSearchQuery([]string{"agent", "workflows", "--limit", "5", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if req.Query != "agent workflows" || req.Limit != 5 {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestSearchRejectsWrongShapeStatusCalls(t *testing.T) {
	for name, run := range map[string]func() error{
		"search status":  func() error { return searchStatus(support.Dependencies{}, []string{"extra"}) },
		"reindex status": func() error { return reindexStatus(support.Dependencies{}, []string{"extra"}) },
		"reindex cancel": func() error { return reindexCancel(support.Dependencies{}, []string{"extra"}) },
		"reindex run":    func() error { return reindexRun(support.Dependencies{}, []string{"unexpected"}) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(); err == nil {
				t.Fatal("expected wrong-shape call to fail before making a request")
			}
		})
	}
}
