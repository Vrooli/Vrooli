package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"prose-studio/internal/prose"
)

// The gateway is the only generation fixture. The CLI, queue, SQLite store,
// project snapshots, HTTP handlers and idempotency records are real.
type manuscriptGateway struct{ calls atomic.Int32 }

func (g *manuscriptGateway) Generate(_ context.Context, q prose.GatewayRequest) ([]prose.GatewayCandidate, error) {
	if q.Locality != "local_only" || !strings.Contains(q.Query, "packet-only") {
		return nil, fmt.Errorf("wrong locality or missing evidence")
	}
	var body string
	switch g.calls.Add(1) {
	case 1:
		body = "The upload stalled without"
	case 2:
		body = "An open SQLite writer can leave committed changes in its journal. Make a consistent backup before changing the schema [1].\n[[END 1]]"
	case 3:
		if !strings.Contains(q.Query, "consistent backup") {
			return nil, fmt.Errorf("previous text lost")
		}
		body = strings.Repeat("Read the backup copy [1].\n", 3) + "[[END 2]]"
	default:
		return nil, fmt.Errorf("unexpected repeated generation")
	}
	return fixtureDraft(q, body)
}

func fixtureDraft(q prose.GatewayRequest, body string) ([]prose.GatewayCandidate, error) {
	if q.SchemaJSON != "" {
		wrapped, err := json.Marshal(map[string]string{"completeDraft": body})
		if err != nil {
			return nil, err
		}
		body = string(wrapped)
	}
	return []prose.GatewayCandidate{{Text: body, Model: "isolated-test", Provider: "fixture"}}, nil
}

const manuscriptPlanJSON = `{"title":"Rehearsing a SQLite upgrade","situation":"technical-article","audience":"Maintainers","purpose":"Recover a consistent copy","continuity":"Use the same closed copy throughout","sources":[{"url":"https://www.sqlite.org/backup.html","notes":"packet-only. SQLite has an online backup API."}],"chapters":[{"title":"Take a copy","brief":"Explain live writes","carry":"One complete backup","minWords":10,"maxWords":40,"sources":[1]},{"title":"Check it","brief":"Inspect the restored records","carry":"Evidence of recovery","minWords":10,"maxWords":40,"sources":[1]}]}`

type manuscriptFixture struct {
	db     *sql.DB
	studio *prose.Studio
	run    func(bool, ...string) string
}

func newManuscriptFixture(t *testing.T, gateway prose.Gateway, situation, planJSON string, dropped *atomic.Bool) manuscriptFixture {
	t.Helper()
	binary := os.Getenv("PROSE_MANUSCRIPT_CLI")
	if binary == "" {
		t.Skip("set PROSE_MANUSCRIPT_CLI to an absolute path to the built CLI")
	}
	require.True(t, filepath.IsAbs(binary))
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "desk.db"))
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	require.NoError(t, prose.EnsureSchema(db))
	s := prose.NewStudio(prose.NewWithGateway(db, gateway))
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	_, err = s.PutSituation(ctx, prose.Situation{ID: situation, Title: "Manuscript", Instructions: "Use only the approved packet."})
	require.NoError(t, err)
	require.NoError(t, s.Start(ctx))
	router := mux.NewRouter()
	Module(s).Mount(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/health") {
			fmt.Fprint(w, `{"status":"healthy"}`)
			return
		}
		if dropped != nil && strings.Contains(r.Header.Get("Idempotency-Key"), ":accept:") && !dropped.Swap(true) {
			// Lose an acknowledgement after commit, forcing recovery by request ID.
			local := httptest.NewRecorder()
			router.ServeHTTP(local, r)
			if local.Code != 200 {
				t.Errorf("decision failed: %s", local.Body)
			}
			http.Error(w, "simulated lost response", 503)
			return
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	plan := filepath.Join(dir, "plan.json")
	require.NoError(t, os.WriteFile(plan, []byte(planJSON), 0600))
	run := func(success bool, flags ...string) string {
		t.Helper()
		timeout, stop := context.WithTimeout(ctx, 90*time.Second)
		defer stop()
		args := []string{"--api-base", server.URL, "write", "manuscript", "--plan", plan, "--key", "backup-writing"}
		cmd := exec.CommandContext(timeout, binary, append(args, flags...)...)
		cmd.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH")}
		data, e := cmd.CombinedOutput()
		if success {
			require.NoError(t, e, "%s", data)
		} else {
			require.Error(t, e, "%s", data)
		}
		require.NotContains(t, string(data), "packet-only")
		return string(data)
	}
	return manuscriptFixture{db, s, run}
}

func TestManuscriptCLI(t *testing.T) {
	var dropped atomic.Bool
	gateway := new(manuscriptGateway)
	f := newManuscriptFixture(t, gateway, "technical-article", manuscriptPlanJSON, &dropped)
	run, db, dir := f.run, f.db, t.TempDir()
	paused := run(false)
	require.Contains(t, paused, "closing marker")
	var id string
	require.NoError(t, db.QueryRow("SELECT id FROM desk_requests").Scan(&id))
	require.Contains(t, run(false, "--retry", id), "simulated lost response")
	require.True(t, dropped.Load())
	var runs int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM studio_runs").Scan(&runs))
	require.Equal(t, 2, runs)
	output := filepath.Join(dir, "copy.md")
	require.Contains(t, run(false, "--out", output), "repeated passage")
	_, err := os.Stat(output)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.NoError(t, db.QueryRow("SELECT id FROM desk_requests WHERE status='pending'").Scan(&id))
	repair := filepath.Join(dir, "second.md")
	require.NoError(t, os.WriteFile(repair, []byte("Reopen the copy and inspect its records. The online backup API works with a live source [1]."), 0600))
	done := run(true, "--repair", id, "--body", repair, "--out", output)
	require.Contains(t, done, `"event":"assembled"`)
	body, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Contains(t, string(body), "schema [1].\n\n## Check it")
	require.Contains(t, string(body), "[1] <https://www.sqlite.org/backup.html>")
	require.NotContains(t, string(body), "packet-only")
	require.NotContains(t, string(body), "[[END")
	run(true)
	require.EqualValues(t, 3, gateway.calls.Load())
	var projectCount int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM desk_projects").Scan(&projectCount))
	require.Equal(t, 1, projectCount)
	var pieces string
	require.NoError(t, db.QueryRow("SELECT json_group_array(id) FROM desk_pieces ORDER BY position").Scan(&pieces))
	var ids []string
	require.NoError(t, json.Unmarshal([]byte(pieces), &ids))
	require.Len(t, ids, 2)
	manual := "Independent edit."
	_, err = f.studio.DeskWrite(t.Context(), prose.DeskMutation{ID: ids[0], Generation: 2, Input: &prose.DeskEdit{Text: &manual}})
	require.NoError(t, err)
	require.Contains(t, run(false), "changed outside")
	t.Logf("Three local-only fixture generations, one explicit repair, two accepted chapters, one project. Recovered a lost acknowledgement, verified ordered Markdown (%d bytes) and rejected an independent edit.", len(body))
}

// Exercise the complete outline and snapshot over a book-length payload.
// Unique numbered words let the test detect any ordering or content loss.
type volumeGateway struct{ count atomic.Int32 }

func (g *volumeGateway) Generate(_ context.Context, q prose.GatewayRequest) ([]prose.GatewayCandidate, error) {
	n := int(g.count.Add(1))
	if q.Locality != "local_only" || !strings.Contains(q.Query, fmt.Sprintf("part %d,", n)) {
		return nil, fmt.Errorf("wrong part")
	}
	if n > 1 && !strings.Contains(q.Query, fmt.Sprintf("w%dEND", (n-1)*3000)) {
		return nil, fmt.Errorf("continuity lost")
	}
	var b strings.Builder
	for i := (n-1)*3000 + 1; i < n*3000; i++ {
		fmt.Fprintf(&b, "w%d ", i)
	}
	fmt.Fprintf(&b, "w%dEND\n[[END %d]]", n*3000, n)
	return fixtureDraft(q, b.String())
}

func TestManuscriptCLIVolume(t *testing.T) {
	g := new(volumeGateway)
	parts := []map[string]any{}
	for i := 1; i <= 20; i++ {
		parts = append(parts, map[string]any{"title": fmt.Sprintf("P%d", i), "brief": "Continue", "carry": "Retain the sequence", "minWords": 3000, "maxWords": 3000})
	}
	plan, err := json.Marshal(map[string]any{"title": "Volume", "situation": "novel-chapter", "audience": "Maintainers", "purpose": "Volume rehearsal", "continuity": "Preserve order", "chapters": parts})
	require.NoError(t, err)
	f := newManuscriptFixture(t, g, "novel-chapter", string(plan), nil)
	output := filepath.Join(t.TempDir(), "book.md")
	require.Contains(t, f.run(true, "--limit", "7"), `"next":8`)
	require.Contains(t, f.run(true, "--out", output), `"words":60000`)
	require.Contains(t, f.run(true), `"event":"assembled"`)
	data, err := os.ReadFile(output)
	require.NoError(t, err)
	partsOut := strings.Split(string(data), "\n## ")
	require.Len(t, partsOut, 21)
	for n := 1; n <= 20; n++ {
		tokens := strings.Fields(partsOut[n])
		require.Len(t, tokens, 3001)
		require.Equal(t, fmt.Sprintf("P%d", n), tokens[0])
		for i := 1; i < 3000; i++ {
			require.Equal(t, fmt.Sprintf("w%d", (n-1)*3000+i), tokens[i])
		}
		require.Equal(t, fmt.Sprintf("w%dEND", n*3000), tokens[3000])
	}
	require.Equal(t, int32(20), g.count.Load())
	var words, projects, revisions int
	require.NoError(t, f.db.QueryRow("SELECT SUM(words),COUNT(DISTINCT project_id),COUNT(DISTINCT head_id) FROM desk_pieces").Scan(&words, &projects, &revisions))
	require.Equal(t, 60000, words)
	require.Equal(t, 1, projects)
	require.Equal(t, 20, revisions)
	t.Logf("Verified each of %d synthetic body words, %d Markdown bytes, %d distinct chapter heads after checkpoint at 7, resume and replay.", words, len(data), revisions)
}
