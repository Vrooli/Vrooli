package brands_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"brand-manager/internal/brands"
	localdb "brand-manager/internal/database"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

type sqliteRepos struct {
	db       *sql.DB
	repo     brands.Repository
	versions brands.VersionRepository
	clock    *scheduletest.FakeClock
}

func newSchemaDB(t *testing.T) *sqliteRepos {
	t.Helper()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(brands.Schema),
	))
	clk := scheduletest.New(time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))
	return &sqliteRepos{
		db:       d,
		repo:     brands.NewSQLiteRepository(d, clk),
		versions: brands.NewSQLiteVersionRepository(d, clk),
		clock:    clk,
	}
}

func TestSQLite_CreateGetRoundTrip(t *testing.T) {
	tr := newSchemaDB(t)
	ctx := context.Background()

	created, err := tr.repo.Create(ctx, brands.Brand{
		Name:       "Acme",
		Identity:   brands.Identity{DisplayName: "Acme Inc", Tagline: "We build"},
		Colors:     brands.Colors{Primary: "#112233", Text: "#000000"},
		Typography: brands.Typography{HeadingFont: "Inter"},
		Voice:      brands.Voice{Tone: "bold", Keywords: []string{"fast", "clean"}},
	})
	require.NoError(t, err)
	require.NotEmpty(t, created.ID)
	require.Equal(t, 1, created.Version)
	require.Equal(t, tr.clock.Now(), created.CreatedAt)

	got, err := tr.repo.Get(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "Acme", got.Name)
	require.Equal(t, "Acme Inc", got.Identity.DisplayName)
	require.Equal(t, "#112233", got.Colors.Primary)
	require.Equal(t, "Inter", got.Typography.HeadingFont)
	require.Equal(t, []string{"fast", "clean"}, got.Voice.Keywords, "slice facet round-trips through JSON")
}

func TestSQLite_GetNotFound(t *testing.T) {
	tr := newSchemaDB(t)
	_, err := tr.repo.Get(context.Background(), "ghost")
	require.ErrorAs(t, err, &brands.ErrBrandNotFound{})
}

func TestSQLite_UpdateIncrementsVersionAndPersists(t *testing.T) {
	tr := newSchemaDB(t)
	ctx := context.Background()

	created, err := tr.repo.Create(ctx, brands.Brand{Name: "Acme"})
	require.NoError(t, err)

	created.Description = "updated"
	updated, err := tr.repo.Update(ctx, created)
	require.NoError(t, err)
	require.Equal(t, 2, updated.Version, "Update increments the stored version")

	got, err := tr.repo.Get(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "updated", got.Description)
	require.Equal(t, 2, got.Version)
}

func TestSQLite_UpdateNotFound(t *testing.T) {
	tr := newSchemaDB(t)
	_, err := tr.repo.Update(context.Background(), brands.Brand{ID: "ghost", Name: "x"})
	require.ErrorAs(t, err, &brands.ErrBrandNotFound{})
}

func TestSQLite_DeleteThenGetMissing(t *testing.T) {
	tr := newSchemaDB(t)
	ctx := context.Background()

	created, err := tr.repo.Create(ctx, brands.Brand{Name: "Acme"})
	require.NoError(t, err)
	require.NoError(t, tr.repo.Delete(ctx, created.ID))

	_, err = tr.repo.Get(ctx, created.ID)
	require.ErrorAs(t, err, &brands.ErrBrandNotFound{})

	require.ErrorAs(t, tr.repo.Delete(ctx, created.ID), &brands.ErrBrandNotFound{},
		"deleting a missing row reports not-found at the repository layer")
}

func TestSQLite_ListFilterAndOrder(t *testing.T) {
	tr := newSchemaDB(t)
	ctx := context.Background()

	// Insert three brands with advancing clock so updated_at ordering is stable.
	for _, name := range []string{"Alpha", "Beta", "Alphabet"} {
		_, err := tr.repo.Create(ctx, brands.Brand{Name: name})
		require.NoError(t, err)
		tr.clock.Advance(time.Minute)
	}

	all, err := tr.repo.List(ctx, brands.ListFilter{Limit: 100})
	require.NoError(t, err)
	require.Len(t, all, 3)
	require.Equal(t, "Alphabet", all[0].Name, "newest-updated first")

	filtered, err := tr.repo.List(ctx, brands.ListFilter{NameContains: "alpha", Limit: 100})
	require.NoError(t, err)
	require.Len(t, filtered, 2, "case-insensitive substring matches Alpha + Alphabet")
}

func TestSQLite_VersionsRoundTrip(t *testing.T) {
	tr := newSchemaDB(t)
	ctx := context.Background()

	created, err := tr.repo.Create(ctx, brands.Brand{Name: "Acme"})
	require.NoError(t, err)

	_, err = tr.versions.CreateVersion(ctx, brands.BrandVersion{BrandID: created.ID, Version: 1, Snapshot: `{"v":1}`})
	require.NoError(t, err)
	tr.clock.Advance(time.Minute)
	_, err = tr.versions.CreateVersion(ctx, brands.BrandVersion{BrandID: created.ID, Version: 2, Snapshot: `{"v":2}`})
	require.NoError(t, err)

	list, err := tr.versions.ListVersions(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, 2, list[0].Version, "versions are newest-first")
	require.Equal(t, 1, list[1].Version)
}

func TestReferenceBeyondTheFirstFiveHundredBrands(t *testing.T) {
	tr := newSchemaDB(t)
	ctx := t.Context()
	service := brands.NewService(tr.repo, tr.versions, nil)
	_, err := tr.repo.Create(ctx, brands.Brand{ID: "old", Name: "Étoile", Slug: "night-sky", MarkAssetID: "mark"})
	require.NoError(t, err)
	// The target is older than every item in even the largest public page.
	_, err = tr.db.Exec(`WITH RECURSIVE entries(n) AS (
 SELECT 1 UNION ALL SELECT n+1 FROM entries WHERE n<501
 )
 INSERT INTO brands(id,name,created_at,updated_at)
 SELECT 'new-'||n,'New '||n,'2026-06-01T00:00:00Z','2026-06-01T00:00:00Z' FROM entries`)
	require.NoError(t, err)
	for _, ref := range []string{" NIGHT-sKy ", "éTOILE"} {
		got, err := service.ResolveReference(ctx, ref)
		require.NoError(t, err)
		require.Equal(t, "old", got.ID)
		require.Equal(t, "mark", got.MarkAssetID)
	}
	// A duplicate outside the first page must still make selection ambiguous.
	_, err = tr.repo.Create(ctx, brands.Brand{ID: "duplicate", Name: "Elsewhere", Slug: "NIGHT-SKY"})
	require.NoError(t, err)
	_, err = service.ResolveReference(ctx, "night-sky")
	require.ErrorAs(t, err, &brands.ErrInvalidBrand{})
	require.ErrorContains(t, err, "brand ID")
}

// Pause after the service reads a valid version and merges edits, before SQL
// compares the version. Another service is free to win the write meanwhile.
type pausedUpdate struct {
	brands.Repository
	ready, proceed chan struct{}
}

func (r pausedUpdate) Update(ctx context.Context, b brands.Brand) (brands.Brand, error) {
	close(r.ready)
	select {
	case <-r.proceed:
		return r.Repository.Update(ctx, b)
	case <-ctx.Done():
		return brands.Brand{}, ctx.Err()
	}
}

func TestConcurrentBrandUpdateRejectsStaleMerge(t *testing.T) {
	for _, tc := range []struct {
		name     string
		expected int
	}{
		{"explicit expected version", 1}, {"implicit read version", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newSchemaDB(t)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			winner := brands.NewService(tr.repo, tr.versions, nil)
			initial, err := winner.Create(ctx, brands.CreateInput{Name: "Original"})
			require.NoError(t, err)
			held := pausedUpdate{tr.repo, make(chan struct{}), make(chan struct{})}
			stale := brands.NewService(held, tr.versions, nil)
			done := make(chan error, 1)
			go func() {
				_, err := stale.Update(ctx, brands.UpdateInput{ID: initial.ID, Name: "Stale", ExpectedVersion: tc.expected})
				done <- err
			}()
			select {
			case <-held.ready:
			case err := <-done:
				t.Fatalf("update ended before reaching SQL: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			_, err = winner.Update(ctx, brands.UpdateInput{ID: initial.ID, Notes: "Winner", ExpectedVersion: 1})
			close(held.proceed)
			staleErr := <-done
			require.NoError(t, err)
			var conflict brands.ErrVersionConflict
			require.ErrorAs(t, staleErr, &conflict)
			require.Equal(t, brands.ErrVersionConflict{ID: initial.ID, Expected: 1, Actual: 2}, conflict)
			got, err := winner.Get(ctx, initial.ID)
			require.NoError(t, err)
			require.Equal(t, "Original", got.Name)
			require.Equal(t, "Winner", got.Notes)
			history, err := winner.ListVersions(ctx, initial.ID)
			require.NoError(t, err)
			require.Len(t, history, 2)
			require.Equal(t, 2, history[0].Version)
			require.Contains(t, history[0].Snapshot, "Winner")
		})
	}
}

func TestConnectMergeCannotOverwriteANewerDraftAtTheSameApproval(t *testing.T) {
	tr := newSchemaDB(t)
	ctx := t.Context()
	stale, err := tr.repo.Create(ctx, brands.Brand{Name: "Original"})
	require.NoError(t, err)
	// A workspace projection refreshes the row while retaining the approval.
	_, err = tr.db.Exec("UPDATE brands SET name=?, updated_at=? WHERE id=?", "Revised draft", "2026-05-01T12:01:00Z", stale.ID)
	require.NoError(t, err)
	stale.Description = "Stale merge"
	_, err = tr.repo.Update(ctx, stale)
	require.ErrorAs(t, err, &brands.ErrVersionConflict{})
	require.ErrorContains(t, err, "Reload the draft")
	current, err := tr.repo.Get(ctx, stale.ID)
	require.NoError(t, err)
	require.Equal(t, "Revised draft", current.Name)
	require.Empty(t, current.Description)
	require.Equal(t, 1, current.Version)
}
