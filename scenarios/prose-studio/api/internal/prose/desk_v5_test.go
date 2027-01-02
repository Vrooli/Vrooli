package prose

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeskV5ReturnToManuscript(t *testing.T) {
	t.Run("finds drafts and ordered work by stable identity [REQ:PS-P0-040]", func(t *testing.T) {
		service, _ := newTestService(t)
		s := NewStudio(service)
		ctx := t.Context()
		created, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{
			Title: "Harbour", Format: "book", Artwork: "mag:3:4",
			Pieces: []DeskNewPiece{{Title: "Opening", Text: "First light."}, {Title: "Closing", Text: "Last bell."}},
		}})
		require.NoError(t, err)
		project := created.(DeskProject)
		require.Len(t, project.Pieces, 2)
		require.NotEmpty(t, project.Pieces[0].ID)
		require.NotEqual(t, project.Pieces[0].ID, project.Pieces[1].ID)
		order := []string{project.Pieces[1].ID, project.Pieces[0].ID}
		changed, err := s.DeskWrite(ctx, DeskMutation{ID: project.ID, Generation: project.Generation, Input: &DeskProjectChange{Order: order}})
		require.NoError(t, err)
		reordered := changed.(DeskProject)
		require.Equal(t, order, []string{reordered.Pieces[0].ID, reordered.Pieces[1].ID})
		require.Equal(t, "Closing", reordered.Pieces[0].Title)
		read, err := s.DeskRead(ctx, "studio_project", project.ID, nil)
		require.NoError(t, err)
		again := read.(DeskProject)
		require.Equal(t, order, []string{again.Pieces[0].ID, again.Pieces[1].ID})
		require.Equal(t, "mag:3:4", again.Artwork)
	})

	t.Run("filters the illustrated library [REQ:PS-P0-040]", func(t *testing.T) {
		service, _ := newTestService(t)
		s := NewStudio(service)
		ctx := t.Context()
		book, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{
			Title: "Harbour", Format: "book", Artwork: "book:2:3",
			Pieces: []DeskNewPiece{{Title: "Tide", Text: "A deep passage."}},
		}})
		require.NoError(t, err)
		bookProject := book.(DeskProject)
		_, err = s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{
			Title: "Letter", Format: "Email", Artwork: "mail:1:2",
			Pieces: []DeskNewPiece{{Title: "Note", Text: "Short reply."}},
		}})
		require.NoError(t, err)
		read, err := s.DeskRead(ctx, "studio_projects", "", url.Values{"format": {"Email"}})
		require.NoError(t, err)
		page := read.(DeskPage)
		require.Equal(t, 1, page.Total)
		require.Equal(t, "Letter", page.Projects[0].Title)
		require.Equal(t, "mail:1:2", page.Projects[0].Artwork)
		require.ElementsMatch(t, []string{"Email", "book"}, page.Formats)
		found, err := s.DeskRead(ctx, "studio_projects", "", url.Values{"q": {"deep passage"}})
		require.NoError(t, err)
		matched := found.(DeskPage)
		require.Equal(t, 1, matched.Total)
		require.Equal(t, bookProject.Pieces[0].ID, matched.Projects[0].MatchedPieceID)
		reviewed := true
		_, err = s.DeskWrite(ctx, DeskMutation{ID: bookProject.Pieces[0].ID, Generation: 1, Input: &DeskEdit{Reviewed: &reviewed}})
		require.NoError(t, err)
		review, err := s.DeskRead(ctx, "studio_projects", "", url.Values{"status": {"review"}})
		require.NoError(t, err)
		require.Equal(t, 1, review.(DeskPage).Total)
		require.Equal(t, "Letter", review.(DeskPage).Projects[0].Title)
	})

	t.Run("recovers archived work [REQ:PS-P0-040]", func(t *testing.T) {
		service, _ := newTestService(t)
		s := NewStudio(service)
		ctx := t.Context()
		created, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{Title: "Shelved", Pieces: []DeskNewPiece{{Title: "Draft", Text: "Keep this."}}}})
		require.NoError(t, err)
		project := created.(DeskProject)
		archived := true
		_, err = s.DeskWrite(ctx, DeskMutation{ID: project.ID, Generation: project.Generation, Input: &DeskProjectChange{Archived: &archived}})
		require.NoError(t, err)
		live, err := s.DeskRead(ctx, "studio_projects", "", nil)
		require.NoError(t, err)
		require.Zero(t, live.(DeskPage).Total)
		archive, err := s.DeskRead(ctx, "studio_projects", "", url.Values{"scope": {"archived"}})
		require.NoError(t, err)
		require.Equal(t, 1, archive.(DeskPage).Total)
		require.True(t, archive.(DeskPage).Projects[0].Archived)
		search, err := s.DeskRead(ctx, "studio_search", "", url.Values{"q": {"Keep"}})
		require.NoError(t, err)
		require.Empty(t, search.(map[string]any)["matches"])
		archived = false
		_, err = s.DeskWrite(ctx, DeskMutation{ID: project.ID, Generation: project.Generation + 1, Input: &DeskProjectChange{Archived: &archived}})
		require.NoError(t, err)
		restored, err := s.DeskRead(ctx, "studio_projects", "", nil)
		require.NoError(t, err)
		require.Equal(t, 1, restored.(DeskPage).Total)
		require.False(t, restored.(DeskPage).Projects[0].Archived)
	})

	t.Run("resumes intake and edits without inference [REQ:PS-P0-040]", func(t *testing.T) {
		service, _ := newTestService(t)
		gateway := &fakeGateway{}
		service.gateway = gateway
		s := NewStudio(service)
		ctx := t.Context()
		raw := json.RawMessage(`{"title":"Partial","text":"Resume here."}`)
		saved, err := s.DeskWrite(ctx, DeskMutation{Generation: 0, Input: &DeskIntake{Draft: raw}})
		require.NoError(t, err)
		require.Equal(t, 1, saved.(DeskIntake).Generation)
		resumed, err := s.DeskRead(ctx, "studio_intake", "", nil)
		require.NoError(t, err)
		require.JSONEq(t, string(raw), string(resumed.(DeskIntake).Draft))
		var piece DeskNewPiece
		require.NoError(t, json.Unmarshal(raw, &piece))
		created, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{Title: "Partial", Pieces: []DeskNewPiece{piece}}})
		require.NoError(t, err)
		id := created.(DeskProject).Pieces[0].ID
		cleared, err := s.DeskWrite(ctx, DeskMutation{Generation: 1, Input: &DeskIntake{Draft: json.RawMessage(`null`)}})
		require.NoError(t, err)
		require.Equal(t, 2, cleared.(DeskIntake).Generation)
		edited := "Edited by hand."
		updated, err := s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 1, Input: &DeskEdit{Text: &edited}})
		require.NoError(t, err)
		require.Equal(t, edited, updated.(DeskPiece).Text)
		require.Empty(t, gateway.calls)
	})

	t.Run("preserves originals and never groups unrelated titles [REQ:PS-P0-040]", func(t *testing.T) {
		service, _ := newTestService(t)
		s := NewStudio(service)
		ctx := t.Context()
		texts := []string{"Shared title\nFirst body.", "Shared title\nSecond body.", "Shared title\nOrphan body."}
		runs := []Run{
			{ID: "run-a", Status: "done", CreatedAt: "2026-01-01", Drafts: []string{texts[0]}},
			{ID: "run-b", Status: "done", CreatedAt: "2026-01-01", Drafts: []string{texts[1]}},
			{ID: "run-c", Status: "done", CreatedAt: "2026-01-01", Request: Brief{RevisionOf: "missing-parent"}, Drafts: []string{texts[2]}},
		}
		for _, run := range runs {
			require.NoError(t, s.persist(ctx, run))
		}
		require.NoError(t, s.projectLegacy(ctx))
		read, err := s.DeskRead(ctx, "studio_projects", "", nil)
		require.NoError(t, err)
		page := read.(DeskPage)
		require.Equal(t, 3, page.Total)
		projects := map[string]bool{}
		var got []string
		for _, project := range page.Projects {
			require.False(t, projects[project.ID])
			projects[project.ID] = true
			require.Len(t, project.Pieces, 1)
			piece, err := s.DeskRead(ctx, "studio_piece", project.Pieces[0].ID, nil)
			require.NoError(t, err)
			got = append(got, piece.(DeskPiece).Text)
		}
		slices.Sort(got)
		want := slices.Clone(texts)
		slices.Sort(want)
		require.Equal(t, want, got)
		checkDeskContent(t, service.db)
		var reasons string
		require.NoError(t, service.db.QueryRow("SELECT group_concat(reason) FROM desk_projection_issues WHERE run_id='run-c'").Scan(&reasons))
		require.True(t, strings.Contains(reasons, "missing ancestor"))
	})
}
