//go:build audio_lab

// Package corpustest exercises the corpus owner with synthetic test fixtures.
package corpustest

import (
	"context"
	"testing"
	"time"

	"audio-tools/internal/corpus"
	"audio-tools/internal/database"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"
)

// ReviewerContext represents authentication at the handler boundary in tests.
func ReviewerContext(ctx context.Context) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Source: identity.SourceScenarioAuthenticator,
		Issuer: "fixture-authenticator", Realm: "fixture", Subject: "synthetic-reviewer",
		Scopes: []string{"audio-tools:write"},
	})
}

// ReviewedClips persists synthetic metadata, reviews it through the corpus
// owner, and returns the reloaded proof-bearing rows in the original order.
func ReviewedClips(t *testing.T, fixtures []corpus.Clip) []corpus.Clip {
	t.Helper()
	db := databasetest.NewSQLite(t)
	ctx := ReviewerContext(context.Background())
	require.NoError(t, apidb.EnsureSchemas(ctx, db,
		apidb.SchemaProviderFunc(database.SystemSchema), apidb.SchemaProviderFunc(corpus.Schema)))
	clock := scheduletest.New(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC))
	repo := corpus.NewSQLiteRepository(db, clock)
	service := corpus.NewService(repo, nil, clock)
	clips := make([]corpus.Clip, 0, len(fixtures))
	for _, clip := range fixtures {
		clip.ReferenceReview = nil
		clip.CreatedAt = clock.Now()
		if clip.BlobKey == "" {
			clip.BlobKey = "synthetic-fixture/" + clip.ID
		}
		clip.ContentSHA256 = corpus.ReferenceDigest(clip.ContentSHA256)
		_, err := repo.Create(ctx, clip)
		require.NoError(t, err)
		reviewed, err := service.ReviewReference(ctx, clip.ID, corpus.ReferenceDigest(clip.ReferenceText), clip.ReferenceText, "synthetic-reviewer", "synthetic-review-fixture")
		require.NoError(t, err)
		clips = append(clips, reviewed)
	}
	return clips
}
