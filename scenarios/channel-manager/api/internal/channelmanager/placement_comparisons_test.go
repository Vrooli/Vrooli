package channelmanager

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
)

func TestSelectFrozenPlacementAndSaveComparison(t *testing.T) {
	ctx := t.Context()
	store := resultsStore(t)
	now := time.Date(2026, 12, 31, 22, 0, 0, 0, time.UTC)
	const key = "pl_G8MumkG3LARfD_rvhou7yA"
	const destination = "https://vrooli.com/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=before-rename&utm_content=" + key + "#web"
	p := PublishedPlacement{Title: "Frame 36", ReleaseID: "publication", WorkspacePostID: 1, DestinationURL: destination, PublishedAt: now.Add(-time.Hour), Source: "verified_provider_receipt", PlatformID: "youtube"}
	other := p
	other.Source = "manual_owner_report"
	original, err := SelectPublished([]PublishedPlacement{other, p}, now)
	require.NoError(t, err)
	require.Len(t, original.Query.Links, 1)
	require.Equal(t, "before-rename", original.Query.Links[0].Campaign)
	require.Equal(t, "Frame 36", original.Bindings[0].Title)
	second := p
	second.ReleaseID = "reused"
	_, err = SelectPublished([]PublishedPlacement{p, second}, now)
	require.ErrorIs(t, err, placement.ErrInvalid)
	second.DestinationURL = strings.Replace(destination, key, "pl_jf_p2PhRlg36FCJW10UiqA", 1)
	both, err := SelectPublished([]PublishedPlacement{p, second}, now)
	require.NoError(t, err)
	require.Len(t, both.Bindings, 2)
	second.ReleaseID = p.ReleaseID
	_, err = SelectPublished([]PublishedPlacement{p, second}, now)
	require.ErrorIs(t, err, placement.ErrInvalid)
	second.PlatformID = "x"
	_, err = SelectPublished([]PublishedPlacement{second}, now)
	require.ErrorIs(t, err, placement.ErrInvalid)
	w := placement.Window{Days: 7, Amounts: []placement.Money{}}
	m := w
	m.Days = 30
	original.Report = placement.Report{Version: placement.Version, Selection: original.Query.Digest(), Observed: now, From: p.PublishedAt, Through: now,
		Releases: []placement.Release{{Key: key, Week: w, Month: m, Cohort: w, Revisions: []string{}}}, Bundle: []placement.Money{}, Unlinked: []placement.Money{},
	}
	for _, stage := range []string{"visits", "checkout", "payments", "product", "settlement"} {
		original.Report.Coverage = append(original.Report.Coverage, placement.Coverage{Stage: stage, State: "unknown"})
	}
	original.Report.Digest = original.Report.DigestOfContents()
	for i := 0; i < 2; i++ {
		saved, err := store.SaveComparison(ctx, original, now)
		require.NoError(t, err)
		require.Equal(t, original, saved)
	}
	newer := original
	newer.Report.PaymentConflicts++
	newer.Report.Digest = newer.Report.DigestOfContents()
	_, err = store.SaveComparison(ctx, newer, now)
	require.ErrorIs(t, err, ResultConflict)
	now = now.AddDate(0, 0, 1)
	_, err = store.SaveComparison(ctx, original, now)
	require.ErrorIs(t, err, placement.ErrInvalid)
	newer.Report.Observed = now
	newer.Report.Through = now
	newer.Report.Digest = newer.Report.DigestOfContents()
	newer, err = store.SaveComparison(ctx, newer, now)
	require.NoError(t, err)
	require.Equal(t, original.Report.Digest, newer.Previous)
	latest, err := store.Comparison(ctx, "latest")
	require.NoError(t, err)
	require.Equal(t, newer, latest)
	require.NotNil(t, latest.Prior)
	require.Equal(t, original.Report.Observed, latest.Prior.Observed)
	// Replaying a read result must discard client-supplied history.
	latest.Prior.Observed = now
	repeated, err := store.SaveComparison(ctx, latest, now)
	require.NoError(t, err)
	require.Equal(t, newer, repeated)
	previous, err := store.Comparison(ctx, latest.Previous)
	require.NoError(t, err)
	require.Equal(t, original, previous)
	days, err := store.ResultDays(ctx, now)
	require.NoError(t, err)
	require.JSONEq(t, "[]", string(days))
	_, err = store.db.ExecContext(ctx, `UPDATE channel_site_comparison SET snapshot=replace(snapshot,'Frame 36','Edited film') WHERE digest=?`, original.Report.Digest)
	require.NoError(t, err)
	_, err = store.Comparison(ctx, original.Report.Digest)
	require.ErrorContains(t, err, "invalid saved comparison")
	_, err = store.Comparison(ctx, "latest")
	require.ErrorContains(t, err, "invalid preceding comparison")
}

func TestPersistPrivatePlacementFixture(t *testing.T) {
	dir := os.Getenv("CHANNEL_MANAGER_PRIVATE_COMPARISON")
	if dir == "" {
		t.Skip("requires LPBS isolated settlement rehearsal")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "report.json"))
	require.NoError(t, err)
	var replay struct {
		Scope     string
		Selection placement.Query
		Report    placement.Report
	}
	require.NoError(t, json.Unmarshal(raw, &replay))
	require.Equal(t, "isolated settlement replay", replay.Scope)
	titles := []string{"Frame 36", "The click test", "What the screenshot missed"}
	require.Len(t, replay.Selection.Links, len(titles))
	var publications []PublishedPlacement
	for i, l := range replay.Selection.Links {
		publications = append(publications, PublishedPlacement{
			Title: titles[i], Source: "verified_provider_receipt", ReleaseID: fmt.Sprintf("fixture-%d", i+1), PlatformID: l.Source,
			PublishedAt: l.Published, WorkspacePostID: int64(i + 21),
			DestinationURL: "https://vrooli.com/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=aquila-first-customers&utm_content=" + l.Key + "#web",
		})
	}
	c, err := SelectPublished(publications, replay.Report.Observed)
	require.NoError(t, err)
	require.Equal(t, replay.Selection, c.Query)
	c.Report = replay.Report
	store := resultsStore(t)
	_, err = store.SaveComparison(t.Context(), c, replay.Report.Observed)
	require.NoError(t, err)
	saved, err := store.Comparison(t.Context(), c.Report.Digest)
	require.NoError(t, err)
	require.Equal(t, c, saved)
	raw, err = json.MarshalIndent(map[string]any{"comparison": saved, "historical": true, "nextChecks": saved.NextChecks()}, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "comparison.json"), raw, 0600))
	// A later reversal reopens the original publication selection.
	late, err := os.ReadFile(filepath.Join(dir, "late.json"))
	if os.IsNotExist(err) {
		return
	}
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(late, &replay))
	require.Equal(t, c.Query, replay.Selection)
	corrected := c
	corrected.Report = replay.Report
	corrected, err = store.SaveComparison(t.Context(), corrected, corrected.Report.Observed)
	require.NoError(t, err)
	require.Equal(t, c.Report.Digest, corrected.Previous)
	require.NotNil(t, corrected.Prior)
	require.Equal(t, saved.Report.Bundle, corrected.Prior.Bundle)
	recovered, err := store.Comparison(t.Context(), corrected.Previous)
	require.NoError(t, err)
	require.Equal(t, saved, recovered)
	require.EqualValues(t, 500, recovered.Report.Bundle[0].Settlement.ProcessorNet-corrected.Report.Bundle[0].Settlement.ProcessorNet)
	raw, err = json.MarshalIndent(map[string]any{"comparison": corrected, "historical": true, "nextChecks": corrected.NextChecks()}, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "latest.json"), raw, 0600))
}
