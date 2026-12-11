package stagedmessages

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func stagedFiles(paths ...string) *v1.StagedMessageSnapshot {
	snapshot := &v1.StagedMessageSnapshot{}
	for _, path := range paths {
		snapshot.Files = append(snapshot.Files, &v1.StagedMessageFile{Path: path})
	}
	return snapshot
}

func TestGitContinuationsSuggestsTheRelatedSeriesHeadWithCarriedWorkLinks(t *testing.T) {
	first := strings.Repeat("1", 40)
	head := strings.Repeat("2", 40)
	reader := &historyGitReader{output: strings.Join([]string{
		fmt.Sprintf("\x1e%s\x1f%d\x1fchore: unrelated\x1f\nunrelated.txt\n", strings.Repeat("3", 40), time.Unix(1_790_000_000, 0).Unix()),
		fmt.Sprintf("\x1e%s\x1f%d\x1ffeat: start series p2\n\nVrooli-Effort: effort:gct-polish\nVrooli-Continues: %s\x1f\na.go\n", head, time.Unix(1_790_000_000, 0).Unix(), first),
		fmt.Sprintf("\x1e%s\x1f%d\x1ffeat: start series p1\n\nVrooli-Effort: effort:gct-polish\nSigned-off-by: Someone <s@example.invalid>\x1f\na.go\nb.go\n", first, time.Unix(1_790_000_000, 0).Unix()),
	}, "")}
	now := time.Unix(1_790_000_100, 0)
	got, err := (GitContinuations{Reader: reader, Now: func() time.Time { return now }}).Continuations(context.Background(), "fixture", stagedFiles("a.go", "b.go"))
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"-c", "core.quotePath=false", "log", "-n", "50", "--no-merges", "--first-parent", "--name-only", "--format=%x1e%H%x1f%ct%x1f%B%x1f", "HEAD", "--"}
	if strings.Join(reader.args, "\x00") != strings.Join(wantArgs, "\x00") {
		t.Fatalf("continuation reader args = %q, want %q", reader.args, wantArgs)
	}
	if len(got) != 1 || got[0].Commit != head {
		t.Fatalf("want only the series head %s (p1 is already continued; unrelated shares nothing), got %+v", head, got)
	}
	if got[0].Subject != "feat: start series p2" || got[0].SharedPaths != 1 || got[0].Reason != "Shares 1 of 2 staged files" {
		t.Fatalf("unexpected candidate facts: %+v", got[0])
	}
	keys := []string{}
	for _, trailer := range got[0].Trailers {
		keys = append(keys, trailer.Key+": "+trailer.Value)
	}
	if strings.Join(keys, "|") != "Vrooli-Effort: effort:gct-polish|Vrooli-Continues: "+head {
		t.Fatalf("want carried work links then the predecessor link, got %v", keys)
	}
}

type historyGitReader struct {
	output string
	args   []string
}

func (r *historyGitReader) Read(_ context.Context, _ string, _ []byte, args ...string) ([]byte, error) {
	r.args = append([]string(nil), args...)
	return []byte(r.output), nil
}

func TestRankContinuationsIgnoresWeakStaleAndUnrelatedCommits(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	commit := func(hash string, age time.Duration, paths ...string) historyCommit {
		return historyCommit{Hash: hash, Time: now.Add(-age), Paths: paths}
	}
	staged := stagedFiles("a.go", "b.go", "c.go", "d.go")
	got := rankContinuations(staged, []historyCommit{
		commit("1111111111", time.Hour, "a.go", "x.go", "y.go", "z.go"),         // one shared path in a broad commit
		commit("2222222222", 20*24*time.Hour, "a.go", "b.go", "c.go", "d.go"),   // too old
		commit("3333333333", 2*time.Hour, "a.go", "b.go"),                       // focused on staged paths
		commit("4444444444", 3*time.Hour, "a.go", "b.go", "c.go", "other/e.go"), // broad overlap
	}, now)
	if len(got) != 2 || got[0].Commit != "3333333333" && got[0].Commit != "4444444444" {
		t.Fatalf("want the two strong recent candidates, got %+v", got)
	}
	for _, candidate := range got {
		if candidate.Commit == "1111111111" || candidate.Commit == "2222222222" {
			t.Fatalf("weak or stale commit suggested: %+v", candidate)
		}
	}
	if none := rankContinuations(staged, nil, now); len(none) != 0 {
		t.Fatalf("empty history must suggest nothing, got %+v", none)
	}
}
