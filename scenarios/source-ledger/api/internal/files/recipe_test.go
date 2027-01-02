package files

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

type recipeEncoder struct {
	conceptEmbedder
	id string
}

func (e *recipeEncoder) RecipeID() string { return e.id }

func TestSameWidthRecipeChangeFencesOldReadersAndWriters(t *testing.T) {
	root := t.TempDir()
	write(t, root, "decision.md", "zircon robust")
	ctx := t.Context()
	first := newService(t, root, &recipeEncoder{id: "model-a"})
	q := Query{Text: "zircon"}
	search(t, first, q)
	work, err := first.embedWork(ctx, DefaultCorpus)
	require.NoError(t, err)
	require.Len(t, work, 1)
	require.NoError(t, first.embedAndStore(ctx, work))
	require.Equal(t, "hybrid", search(t, first, q).Mode)
	open := func(id string) *Service {
		s, err := NewService(ctx, first.store.db, first.roots, &recipeEncoder{id: id}, nil)
		require.NoError(t, err)
		return s
	}
	second := open("model-b")
	res := search(t, second, q)
	require.Equal(t, "lexical", res.Mode)
	require.Len(t, res.Hits, 1)
	require.Equal(t, "SEMANTIC_WARMING", res.Degradations[0].Reason)
	feeds, _, err := second.ListFeeds(ctx, "", "", 0)
	require.NoError(t, err)
	require.Len(t, feeds, 1)
	require.Zero(t, feeds[0].Embedded)
	require.Equal(t, "lexical", search(t, first, q).Mode)
	require.Error(t, first.embedAndStore(ctx, work))
	second.embedBackground(ctx, DefaultCorpus)
	require.Equal(t, "hybrid", search(t, second, q).Mode)
	require.Error(t, first.embedAndStore(ctx, work))
	require.Equal(t, 1, vectorCount(t, second))
	require.Equal(t, "hybrid", search(t, open("model-b"), q).Mode)
	third := open("model-a")
	require.Equal(t, "lexical", search(t, third, q).Mode)
	require.Error(t, first.embedAndStore(ctx, work), "restoring a recipe does not restore its old writer")
	require.NoError(t, third.embedAndStore(ctx, work))
	require.Equal(t, "hybrid", search(t, third, q).Mode)
}

func TestLegacyVectorsDoNotInheritNewRecipe(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "cache.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, schema+"PRAGMA user_version=1;")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO vectors(hash,vec) VALUES (?,zeroblob(0)),(?,?)", chunkHash("zircon"), chunkHash("planner"), encodeVector([]float64{1, 0, 0, 0}))
	require.NoError(t, err)
	root := t.TempDir()
	write(t, root, "a.md", "zircon")
	write(t, root, "b.md", "planner")
	svc, err := NewService(ctx, db, map[string]string{DefaultCorpus: root}, &recipeEncoder{id: "new"}, nil)
	require.NoError(t, err)
	require.True(t, svc.syncCorpus(ctx, DefaultCorpus))
	res := search(t, svc, Query{Text: "zircon"})
	require.Equal(t, "lexical", res.Mode)
	todo, err := svc.embedWork(ctx, DefaultCorpus)
	require.NoError(t, err)
	require.Len(t, todo, 2)
	require.NoError(t, svc.embedAndStore(ctx, todo))
	require.Equal(t, 2, vectorCount(t, svc))
	require.Equal(t, "hybrid", search(t, svc, Query{Text: "zircon"}).Mode)
}
