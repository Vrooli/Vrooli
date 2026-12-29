package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type replayNovelGateway struct {
	anchors  []string
	ending   string
	calls    int
	requests []GatewayRequest
}

var (
	replayBeatBudget = regexp.MustCompile(`Write (\d+) to (\d+) new words in beat \d`)
	replayDetailList = regexp.MustCompile(`Concrete details required in this beat[^:]*: (.+?)\.\n`)
)

func (g *replayNovelGateway) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	g.requests = append(g.requests, req)
	g.calls++
	words := 360
	if m := replayBeatBudget.FindStringSubmatch(req.Instruction); len(m) == 3 {
		low, _ := strconv.Atoi(m[1])
		high, _ := strconv.Atoi(m[2])
		words = max(40, (low+high)/2)
	}
	terms := append([]string{}, g.anchors...)
	if m := replayDetailList.FindStringSubmatch(req.Instruction); len(m) == 2 {
		for _, item := range strings.Split(m[1], ", ") {
			if item = strings.TrimSpace(item); item != "" {
				terms = append(terms, item)
			}
		}
	}
	seed := "replay" + strings.Repeat("x", (g.calls-1)%20+1)
	text := novelStagingProse(seed, words, terms...)
	if strings.Contains(req.Instruction, "This is the final beat.") && g.ending != "" {
		text += "\n\n" + g.ending
	}
	return []GatewayCandidate{{Text: text, Model: "local", Provider: "test"}}, nil
}

func TestNovelContinuityReplayFromSyntheticStudioDB(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("PROSE_STUDIO_NOVEL_REPLAY_DB"))
	if path == "" {
		t.Skip("set PROSE_STUDIO_NOVEL_REPLAY_DB to an isolated synthetic studio.db to replay local prompts")
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))

	var raw string
	err = db.QueryRow(`SELECT payload FROM studio_runs
		WHERE json_extract(payload,'$.request.message') LIKE 'Write only part%'
		  AND coalesce(json_extract(payload,'$.request.context'),'') <> ''
		ORDER BY rowid DESC LIMIT 1`).Scan(&raw)
	var run Run
	if err == sql.ErrNoRows {
		message, ctx := novelContinuityFixture(1, "The Crossing",
			"Mara loads the ferry at dawn and checks the 18-passenger limit. She notices the lighthouse lens is intact.",
			"The bell rang once across the harbor.")
		run = Run{
			ID:        "synthetic-replay-run",
			Status:    "done",
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
			Request:   Brief{Message: message, Context: ctx, Count: 1, LocalOnly: true},
			Situation: &Situation{ID: "novel-chapter"},
		}
		payload, marshalErr := json.Marshal(run)
		require.NoError(t, marshalErr)
		_, err = db.Exec(`INSERT INTO studio_runs(id,created,status,payload) VALUES(?,?,?,?)`,
			run.ID, run.CreatedAt, run.Status, string(payload))
		require.NoError(t, err)
	} else {
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal([]byte(raw), &run))
	}
	if run.Situation == nil {
		run.Situation = &Situation{ID: "novel-chapter"}
	}
	run.Status = "running"
	run.Request.LocalOnly = true
	run.Drafts, run.Steps, run.LengthRepair, run.Error, run.Model = nil, nil, nil, "", ""
	studio := NewStudio(NewWithGateway(db, &replayNovelGateway{}))
	loaded, err := studio.Run(context.Background(), run.ID)
	require.NoError(t, err)
	require.Equal(t, run.Request.Message, loaded.Request.Message)
	require.Equal(t, run.Request.Context, loaded.Request.Context)
	loaded.Request.LocalOnly = true
	loaded.Situation = run.Situation
	loaded.Drafts, loaded.Steps, loaded.LengthRepair, loaded.Error, loaded.Model = nil, nil, nil, "", ""

	contract := loaded.novelContract()
	g := &replayNovelGateway{anchors: contract.anchors, ending: contract.ending}
	service := NewWithGateway(db, g)
	studio = NewStudio(service)
	drafts, err := studio.completeDrafts(context.Background(), &loaded, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	require.NotEmpty(t, g.requests)

	w, ok := loaded.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&loaded, w, contract)
	expected := novelStageContinuity(&loaded, contract, plan)
	require.NotEmpty(t, expected)
	if strings.Contains(loaded.Request.Context, "Mara Quill") {
		require.Contains(t, expected, "granite tower built 1884")
		require.Contains(t, expected, "died in 2019")
		require.NotContains(t, expected, "cracked lens")
	}
	if strings.Contains(loaded.Request.Context, "Halloway Swing Bridge") {
		require.Contains(t, expected, "north steel truss")
		require.Contains(t, expected, "Lena Voss")
		require.Contains(t, expected, "Owen Tate")
	}
	for i, req := range g.requests {
		var fields map[string]string
		require.NoError(t, json.Unmarshal([]byte(req.Query), &fields), "request %d query", i)
		require.Equal(t, expected, fields["continuity"], "request %d continuity", i)
		require.NotContains(t, fields["continuity"], "Consistency ledger", "request %d", i)
		require.Contains(t, req.Instruction, "never contradict", "request %d", i)
		require.NotContains(t, fields["continuity"], novelContinuityFutureEnding, "request %d", i)
	}
}
