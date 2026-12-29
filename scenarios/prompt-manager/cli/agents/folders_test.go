package agents

import (
	"errors"
	"strings"
	"testing"

	clitest "prompt-manager/cli/internal/testutil"
)

func TestFolderInvalidArgumentsNeverReachAPI(t *testing.T) {
	ctx := clitest.NewContext(t)
	for _, args := range [][]string{{"list", "unexpected"}, {"preview"}, {"link", "   "}, {"unlink", "one", "two"}, {"unknown", "id"}} {
		if err := runFolder(ctx, args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	ctx.RequireNoRequests()
}

func TestFolderPreviewShowsPartialResultsAndEscapesNames(t *testing.T) {
	ctx := clitest.NewContext(t)
	ctx.Respond("POST", "/agent-folders/preview", map[string]any{
		"root":   map[string]any{"id": "r1", "name": "Docs", "linked": true},
		"status": "partial", "duplicates": 2,
		"matches": []map[string]string{{"id": "m1", "name": "One\nTwo", "path": "a/agent.json"}},
	})
	out, _, err := clitest.Output(t, func() error { return runFolder(ctx, []string{"preview", "r1"}) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"r1", "linked=true", "partial", "duplicates=2", `One\nTwo`, "a/agent.json"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}

func TestFolderRevocationProducesNoReceipt(t *testing.T) {
	ctx := clitest.NewContext(t)
	denied := errors.New("access revoked")
	ctx.Fail("POST", "/agent-folders/link", denied)
	out, _, err := clitest.Output(t, func() error { return runFolder(ctx, []string{"link", "r1", "--json"}) })
	if !errors.Is(err, denied) || out != "" {
		t.Fatalf("output %q error %v", out, err)
	}
}

func TestFolderCheckRedactsAndFailsClosed(t *testing.T) {
	root, candidate := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, root, status string
		read               bool
		count              int
	}{
		{"verified", root, "available", true, 1}, {"partial", root, "partial", true, 1}, {"wrong root", candidate, "available", true, 1}, {"missing", root, "available", true, 0}, {"duplicate", root, "available", true, 2}, {"writable", root, "available", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := clitest.NewContext(t)
			matches := []map[string]string{{"id": "other", "path": "private/agent.json"}}
			for i := 0; i < tc.count; i++ {
				matches = append(matches, map[string]string{"id": candidate, "path": "secret/AGENT.md"})
			}
			ctx.Respond("POST", "/agent-folders/preview", map[string]any{"root": map[string]string{"id": tc.root, "name": "private"}, "status": tc.status, "readOnly": tc.read, "matches": matches})
			out, _, err := clitest.Output(t, func() error { return runFolder(ctx, []string{"check", root, candidate, "--json"}) })
			if tc.name == "verified" {
				if err != nil || strings.TrimSpace(out) != `{"adapter":"folder/v1","evidence":"filename","marker":"AGENT.md","readOnly":true}` {
					t.Fatalf("check: %q %v", out, err)
				}
			} else if err == nil || out != "" {
				t.Fatalf("invalid receipt: %q %v", out, err)
			}
		})
	}
}
