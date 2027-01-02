package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"prose-studio/internal/prose"
)

// Exercise the installed CLI against an isolated failed lookup. No external
// search, personal session or persistent writing history is used.
func TestLiveRecoveryCLI(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_RECOVERY_TEST") != "1" {
		t.Skip("opt-in CLI and local generation check")
	}
	db, call := localWritingCLI(t)
	failed := `{"id":"demo-lookup","status":"failed","situation":{"id":"email","title":"Email","skills":["synthetic-unavailable-skill"]},"guidance":["Write a short email. Use the source only for scheduling facts."],"error":"research: source unavailable","request":{"situation":"email","message":"Write a brief email confirming which day the workshop opens. Cite the supplied passage with [1].","context":"Private notes","count":1,"research":true,"sourceUrls":["https://example.org/schedule?private=yes"]},"evidence":{"recovery":[{"url":"https://example.org/schedule?private=yes","action":"user_review","skill":"browser-agent-access","receiptId":"synthetic-receipt","instruction":"Ask for a permitted excerpt."}]}}`
	_, err := db.Exec(`INSERT INTO studio_runs(id,created,status,payload) VALUES('demo-lookup','2026-01-01','failed',?)`, failed)
	require.NoError(t, err)
	handoff := string(call("", "handoff", "demo-lookup", "--json"))
	require.Contains(t, handoff, "synthetic-receipt")
	require.Contains(t, handoff, "prose-studio write recover demo-lookup --browser-source -")
	require.NotContains(t, strings.ToLower(handoff), "private notes")
	require.NotContains(t, handoff, "private=yes")
	require.NotContains(t, handoff, "Write a brief")
	excerpt := `{"url":"https://example.org/schedule","retrievedAt":"2026-01-01T00:00:00Z","excerpt":"The workshop opens on Tuesday."}`
	queued := call(excerpt, "recover", "demo-lookup", "--browser-source", "-", "--json")
	require.NotContains(t, string(queued), "Private notes")
	var r prose.Run
	require.NoError(t, json.Unmarshal(queued, &r))
	require.Equal(t, "demo-lookup", r.RecoveredFrom)
	raw := call("", "status", r.ID, "--wait", "--timeout", "5m", "--json")
	require.NoError(t, json.Unmarshal(raw, &r))
	require.Equal(t, "done", r.Status, r.Error)
	require.True(t, r.Request.LocalOnly)
	require.Equal(t, []string{"Write a short email. Use the source only for scheduling facts."}, r.Guidance)
	require.False(t, r.Request.Research)
	require.Len(t, r.Evidence.Citations, 1)
	require.Equal(t, "browser", r.Evidence.Citations[0].Origin)
	require.Empty(t, r.Evidence.Citations[0].ReceiptID)
	require.Len(t, r.Drafts, 1)
	require.Contains(t, r.Drafts[0], "Tuesday")
	require.Contains(t, r.Drafts[0], "[1]")
	t.Log(r.Model, r.Drafts[0])
	// Exercise a manual save and a second local pass with the same unverified
	// observation. A fresh skill lookup would fail on this synthetic situation.
	var edited, revised prose.Run
	require.NoError(t, json.Unmarshal(call("", "save", "--revision-of", r.ID, "--draft", "Hi Kim, the workshop opens on Tuesday [1].", "--json"), &edited))
	require.Equal(t, r.ID, edited.Request.RevisionOf)
	require.Equal(t, r.Evidence, edited.Evidence)
	require.Empty(t, edited.Steps)
	raw = call("", "Shorten the message to Kim. Keep the day and the citation [1].", "--revision-of", edited.ID, "--wait", "--timeout", "5m", "--json")
	require.NoError(t, json.Unmarshal(raw, &revised))
	require.Equal(t, "done", revised.Status, revised.Error)
	require.Equal(t, edited.ID, revised.Request.RevisionOf)
	require.True(t, revised.Request.LocalOnly)
	require.False(t, revised.Request.Research)
	require.Equal(t, r.Evidence, revised.Evidence)
	require.Equal(t, r.Guidance, revised.Guidance)
	require.Len(t, revised.Drafts, 1)
	t.Log(revised.Model, revised.Drafts[0])
	require.Contains(t, revised.Drafts[0], "Tuesday")
	require.Contains(t, revised.Drafts[0], "[1]")

	const source = "Jordan Lee\n[[page-break]]\n# Experience\n| **I was responsible for testing checkout forms.** | [Work](https://example.org/portfolio) |"
	sample := prose.Run{ID: "focused", Status: "done", Situation: &prose.Situation{ID: "resume"}, Guidance: []string{"Keep résumé statements factual and concise."}, Request: prose.Brief{Situation: "resume", Message: "Improve a résumé", Mode: "completion"}, Drafts: []string{source}}
	payload, err := json.Marshal(sample)
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO studio_runs(id,created,status,payload) VALUES('focused','2026-01-02','done',?)", string(payload))
	require.NoError(t, err)
	var focused prose.Run
	raw = call("", "Rewrite as a concise action beginning with Tested. Keep checkout forms.", "--revision-of", "focused", "--passage", "I was responsible for testing checkout forms.", "--wait", "--timeout", "5m", "--json")
	require.NoError(t, json.Unmarshal(raw, &focused))
	require.Equal(t, "done", focused.Status, focused.Error)
	require.Len(t, focused.Drafts, 1)
	t.Log(focused.Model, focused.Drafts[0])
	require.Regexp(t, `^Jordan Lee\n\[\[page-break\]\]\n# Experience\n\| \*\*Tested [^*]*checkout forms[^*]*\*\* \| \[Work\]\(https://example.org/portfolio\) \|$`, focused.Drafts[0])
}

func localWritingCLI(t *testing.T) (*sql.DB, func(string, ...string) []byte) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "studio.db"))
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	// Mirror the production pool so the background worker and HTTP handler serialize writes.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	require.NoError(t, prose.EnsureSchema(db))
	s := prose.NewStudio(prose.NewWithGateway(db, prose.HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}))
	ctx, cancel := context.WithTimeout(t.Context(), 11*time.Minute)
	t.Cleanup(cancel)
	require.NoError(t, s.Start(ctx))
	router := mux.NewRouter()
	Module(s).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	call := func(input string, args ...string) []byte {
		cmd := exec.CommandContext(ctx, "prose-studio", append([]string{"--api-base", server.URL, "write"}, args...)...)
		cmd.Stdin = strings.NewReader(input)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		raw, err := cmd.Output()
		require.NoError(t, err, stderr.String())
		return raw
	}
	return db, call
}

func TestLivePairedApplicationCLI(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_APPLICATION_TEST") != "1" {
		t.Skip("opt-in local generation with saved material")
	}
	db, call := localWritingCLI(t)
	// There are deliberately no current job records to consult.
	_, err := db.Exec(`INSERT INTO studio_runs(id,created,status,payload) VALUES('sample-resume','2026-01-01','done',?)`, `{"id":"sample-resume","status":"done","request":{"situation":"resume","message":"Private original","context":"Private notes"},"drafts":["Unverified draft says I won an award."],"material":{"opening":{"id":"job","title":"Accessibility reviewer","company":"Orchard Studio","description":"Review checkout on mobile. Desired: 8 years of experience."},"facts":[{"id":"a","label":"Checkout","content":"I tested 12 checkout flows using keyboard navigation and documented focus order defects."}]}}`)
	require.NoError(t, err)
	raw := call("", "Write a short application letter in under 100 words. Mention the employer and the number of flows tested. Omit unsupported claims, greetings and signatures.", "--material-from", "sample-resume", "--situation", "cover-letter", "--count", "1", "--wait", "--timeout", "5m", "--json")
	var result prose.Run
	require.NoError(t, json.Unmarshal(raw, &result))
	require.Equal(t, "done", result.Status, result.Error)
	require.Equal(t, "sample-resume", result.Request.MaterialFrom)
	require.True(t, result.Request.LocalOnly)
	require.Empty(t, result.Request.Draft)
	require.Empty(t, result.Request.Context)
	require.Equal(t, "cover-letter", result.Situation.ID)
	require.Greater(t, len(result.Guidance), 1)
	require.Len(t, result.Drafts, 1)
	draft := strings.ToLower(result.Drafts[0])
	t.Log(result.Model, draft)
	require.Contains(t, draft, "tested 12 checkout flows")
	require.Contains(t, draft, "orchard studio")
	require.NotContains(t, draft, "8 years")
	require.NotContains(t, draft, "award")
	history := string(call("", "history", "--summary", "--json"))
	require.Contains(t, history, "materialFrom")
	require.NotContains(t, history, "focus order defects")
}
