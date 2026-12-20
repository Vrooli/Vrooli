package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCitationsRequireCurrentPolicyAndUnchangedFile(t *testing.T) {
	root := t.TempDir()
	const name = "topics/work/decisions.md"
	write(t, root, name, "zircon accepted\n")
	write(t, root, "topics/work/team.md", "zircon shared\n")
	svc := newService(t, root, nil)
	result := search(t, svc, Query{Text: "zircon"})
	require.Len(t, result.Hits, 2)
	versions := map[string]string{}
	for _, hit := range result.Hits {
		require.Len(t, hit.Revision, 64)
		versions[hit.Path] = hit.Revision
	}
	check := func(expected bool) {
		t.Helper()
		ok, err := svc.CheckCitations(t.Context(), "", versions)
		require.NoError(t, err)
		require.Equal(t, expected, ok)
	}
	check(true)
	write(t, root, "topics/unrelated/feeds.json", "{")
	check(true)
	write(t, root, "topics/work/feeds.json", `{"private":["decisions.md"]}`)
	check(false)
	write(t, root, "topics/work/feeds.json", `{}`)
	check(true)
	write(t, root, "topics/work/feeds.json", `{"feeds":{"old":["decisions.md"]}}`)
	check(false)
	write(t, root, "topics/work/feeds.json", `{}`)
	info, err := os.Stat(filepath.Join(root, name))
	require.NoError(t, err)
	write(t, root, name, "zircon rejected\n")
	require.NoError(t, os.Chtimes(filepath.Join(root, name), info.ModTime(), info.ModTime()))
	check(false)
	// Release checks must leave index reconciliation to the next search.
	fresh := search(t, svc, Query{Text: "zircon"})
	require.Equal(t, 1, fresh.Sync.Changed)
	for _, hit := range fresh.Hits {
		versions[hit.Path] = hit.Revision
	}
	check(true)
	require.NoError(t, os.Remove(filepath.Join(root, name)))
	check(false)
}

func TestCitationTailAndInvalidInput(t *testing.T) {
	root := t.TempDir()
	write(t, root, "topics/a/log.csv", strings.Repeat("entry,row\n", 200)+"zircon,done\n")
	write(t, root, "feeds.json", `{"max_file_kb":1}`)
	svc := newService(t, root, nil)
	res := search(t, svc, Query{Text: "zircon"})
	require.Len(t, res.Hits, 1)
	hit := res.Hits[0]
	require.True(t, hit.Truncated)
	versions := map[string]string{hit.Path: hit.Revision}
	ok, err := svc.CheckCitations(t.Context(), "", versions)
	require.NoError(t, err)
	require.True(t, ok)
	for _, set := range []map[string]string{nil, {"../other": hit.Revision}, {hit.Path: ""}, {hit.Path: strings.Repeat("0", 64)}} {
		ok, err = svc.CheckCitations(t.Context(), "", set)
		require.NoError(t, err)
		require.False(t, ok)
	}
	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()
	ok, err = svc.CheckCitations(ctx, "", versions)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.False(t, ok)
	write(t, root, "feeds.json", `{"max_file_kb":2}`)
	ok, err = svc.CheckCitations(t.Context(), "", versions)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestCitationVisibilityUsesAllDirectoryBatches(t *testing.T) {
	root := t.TempDir()
	const name = "topics/work/decision.md"
	write(t, root, name, "zircon")
	write(t, root, "feeds.json", `{"dataset_files":301}`)
	for i := range 300 {
		write(t, root, fmt.Sprintf("topics/work/%03d.md", i), "ordinary")
	}
	svc := newService(t, root, nil)
	res := search(t, svc, Query{Text: "zircon", Topic: "work"})
	require.Len(t, res.Hits, 1)
	versions := map[string]string{name: res.Hits[0].Revision}
	check := func(want bool) {
		t.Helper()
		ok, err := svc.CheckCitations(t.Context(), "", versions)
		require.NoError(t, err)
		require.Equal(t, want, ok)
		require.Equal(t, Walk(root, "").Entries, Walk(root, "work").Entries)
	}
	check(true)
	write(t, root, "topics/work/extra.md", "ordinary")
	check(false)
	require.NoError(t, os.Remove(filepath.Join(root, "topics/work/extra.md")))
	check(true)
	write(t, root, "topics/work/go.mod", "module example")
	check(false)
}

func TestTopicWalkRequiresDirectory(t *testing.T) {
	root := t.TempDir()
	write(t, root, "topics/work.md", "zircon")
	require.Empty(t, Walk(root, "work.md").Entries)
	require.Len(t, Walk(root, "").Entries, 1)
}
