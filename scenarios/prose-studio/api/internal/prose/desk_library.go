package prose

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func deskLimit(q url.Values) int {
	n, _ := strconv.Atoi(q.Get("limit"))
	if n <= 0 {
		return 48
	}
	return min(n, 200)
}

func deskProject(ctx context.Context, tx *sql.Tx, id string) (DeskProject, error) {
	page, err := deskProjects(ctx, tx, id, url.Values{})
	if err != nil {
		return DeskProject{}, err
	}
	if len(page.Projects) == 0 {
		return DeskProject{}, sql.ErrNoRows
	}
	return page.Projects[0], nil
}

// Outline reads deliberately exclude manuscript text, evidence and notes.
func deskProjects(ctx context.Context, tx *sql.Tx, id string, q url.Values) (DeskPage, error) {
	page := DeskPage{Projects: []DeskProject{}, Formats: []string{}}
	projects, err := readDeskProjects(ctx, tx, id, q)
	if err != nil {
		return page, err
	}
	filter := newDeskFilter(q)
	if err = page.loadOutlines(ctx, tx, id, projects, filter); err != nil {
		return page, err
	}
	for _, p := range projects {
		if p.Status == "" {
			p.Status = "unreviewed"
		}
		page.addFormat(p.Format)
		if p.MatchedPieceID != "" || filter.matchesProject(p) {
			page.Projects = append(page.Projects, *p)
		}
	}
	slices.Sort(page.Formats)
	return page.sortedPage(q)
}

type deskFilter struct{ term, format, status, runID string }

func newDeskFilter(q url.Values) deskFilter {
	f := deskFilter{strings.ToLower(strings.TrimSpace(q.Get("q"))), q.Get("format"), q.Get("status"), q.Get("runId")}
	if f.format == "all" {
		f.format = ""
	}
	if f.status == "all" {
		f.status = ""
	}
	return f
}

func (f deskFilter) matchesProject(p *DeskProject) bool {
	return f.runID == "" && f.status == "" && (f.format == "" || f.format == p.Format) && strings.Contains(strings.ToLower(p.Title), f.term)
}

func (f deskFilter) matchesStatus(p DeskPiece) bool {
	switch f.status {
	case "":
		return true
	case "review":
		return p.Status != "reviewed"
	case "open":
		return p.Status == "open" || p.OpenNotes > 0
	default:
		return p.Status == f.status
	}
}

func (f deskFilter) matches(p DeskPiece, project *DeskProject, match bool) bool {
	if f.runID != "" && p.RunID != f.runID {
		return false
	}
	if f.format != "" && p.Format != f.format && project.Format != f.format {
		return false
	}
	return f.matchesStatus(p) && (match || strings.Contains(strings.ToLower(project.Title), f.term))
}

func readDeskProjects(ctx context.Context, tx *sql.Tx, id string, q url.Values) (map[string]*DeskProject, error) {
	query := `SELECT id,title,artwork,format,pinned,archived,unfiled,generation,updated_at,
 (SELECT count(DISTINCT n.id) FROM desk_pieces part JOIN desk_notes n ON n.owner=part.owner AND (n.piece_id=part.id OR n.peer_id=part.id)
 WHERE part.owner=j.owner AND part.project_id=j.id AND part.cut=0 AND n.resolved=0)
 FROM desk_projects j WHERE owner=?`
	args := []any{deskOwner}
	if id != "" {
		query += " AND id=?"
		args = append(args, id)
	} else {
		switch q.Get("scope") {
		case "archived":
			query += " AND archived=1"
		case "unfiled":
			query += " AND archived=0 AND unfiled=1"
		case "pinned":
			query += " AND archived=0 AND pinned=1"
		case "", "all":
			if q.Get("runId") == "" {
				query += " AND archived=0"
			}
		default:
			return nil, errors.New("unknown project scope")
		}
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := map[string]*DeskProject{}
	for rows.Next() {
		p := &DeskProject{Pieces: []DeskPiece{}}
		if err = rows.Scan(&p.ID, &p.Title, &p.Artwork, &p.Format, &p.Pinned, &p.Archived, &p.Unfiled, &p.Generation, &p.UpdatedAt, &p.OpenNotes); err != nil {
			return nil, err
		}
		projects[p.ID] = p
	}
	return projects, rows.Err()
}

func (page *DeskPage) addFormat(format string) {
	if !slices.Contains(page.Formats, format) {
		page.Formats = append(page.Formats, format)
	}
}

var reviewRank = map[string]int{"reviewed": 1, "unreviewed": 2, "open": 3, "pending": 4, "changed": 5}

func (page *DeskPage) loadOutlines(ctx context.Context, tx *sql.Tx, id string, projects map[string]*DeskProject, filter deskFilter) error {
	term := filter.term
	query := `SELECT p.id,p.project_id,p.title,p.format,p.position,p.cut,p.generation,p.head_id,p.words,p.updated_at,p.run_id,p.version,p.reviewed_id!='' AND p.reviewed_generation=p.generation,` + deskStatus + `,
 (SELECT count(*) FROM desk_notes n WHERE n.owner=p.owner AND (n.piece_id=p.id OR n.peer_id=p.id) AND n.resolved=0),
 CASE WHEN ?='' THEN 0 ELSE instr(lower(p.title),?) OR instr(lower(p.text),?) OR EXISTS(SELECT 1 FROM desk_notes n WHERE n.owner=p.owner AND (n.piece_id=p.id OR n.peer_id=p.id) AND instr(lower(n.text),?)) OR EXISTS(SELECT 1 FROM desk_versions v WHERE v.owner=p.owner AND v.piece_id=p.id AND (instr(lower(v.label),?) OR instr(lower(v.text),?))) END
 FROM desk_pieces p WHERE p.owner=?`
	args := []any{term, term, term, term, term, term, deskOwner}
	if id != "" {
		query += " AND p.project_id=?"
		args = append(args, id)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY p.project_id,p.position", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p DeskPiece
		var match bool
		if err = rows.Scan(&p.ID, &p.ProjectID, &p.Title, &p.Format, &p.Position, &p.Cut, &p.Generation, &p.HeadID, &p.Words, &p.UpdatedAt, &p.RunID, &p.Version, &p.Reviewed, &p.Status, &p.OpenNotes, &match); err != nil {
			return err
		}
		project := projects[p.ProjectID]
		if project == nil {
			continue
		}

		p.applyOpenNotes()
		project.Pieces = append(project.Pieces, p)
		if p.Cut {
			continue
		}
		project.Words += p.Words
		if reviewRank[p.Status] > reviewRank[project.Status] {
			project.Status = p.Status
		}
		page.addFormat(p.Format)
		if project.MatchedPieceID == "" && filter.matches(p, project, match) {
			project.MatchedPieceID = p.ID
		}
	}
	return rows.Err()
}

func projectOrder(a, b DeskProject, order string) int {
	if a.Pinned != b.Pinned {
		if a.Pinned {
			return -1
		}
		return 1
	}
	switch order {
	case "title":
		return cmp.Compare(a.Title, b.Title)
	case "oldest":
		return cmp.Compare(a.UpdatedAt, b.UpdatedAt)
	case "notes":
		return cmp.Compare(b.OpenNotes, a.OpenNotes)
	case "words":
		return cmp.Compare(b.Words, a.Words)
	default:
		return cmp.Compare(b.UpdatedAt, a.UpdatedAt)
	}
}

func (page DeskPage) sortedPage(q url.Values) (DeskPage, error) {
	order := q.Get("order")
	slices.SortFunc(page.Projects, func(a, b DeskProject) int { return cmp.Or(projectOrder(a, b, order), cmp.Compare(a.ID, b.ID)) })
	page.Total = len(page.Projects)
	if cursor := q.Get("cursor"); cursor != "" {
		i := slices.IndexFunc(page.Projects, func(p DeskProject) bool { return p.ID == cursor })
		if i < 0 {
			return page, errors.New("the library changed. Reload the first page")
		}
		page.Projects = page.Projects[i+1:]
	}
	if n := deskLimit(q); len(page.Projects) > n {
		page.Projects = page.Projects[:n]
		page.NextCursor = page.Projects[n-1].ID
	}
	return page, nil
}

func (s *Studio) DeskRead(ctx context.Context, op, id string, q url.Values) (any, error) {
	if op == "studio_projects" || op == "studio_search" {
		if err := s.projectLegacy(ctx); err != nil {
			return nil, err
		}
	}
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return deskResource(ctx, tx, op, id, q)
}

func deskResource(ctx context.Context, tx *sql.Tx, op, id string, q url.Values) (any, error) {
	switch op {
	case "studio_intake":
		return deskIntake(ctx, tx)
	case "studio_projects":
		return deskProjects(ctx, tx, "", q)
	case "studio_project":
		return deskProject(ctx, tx, id)
	case "studio_piece":
		p, err := deskPiece(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		p.CurrentChecks = currentDeskAuthorChecks(p)
		return p, nil
	case "studio_versions":
		versions, err := deskVersions(ctx, tx, id)
		if err == nil && len(versions) == 0 {
			return nil, sql.ErrNoRows
		}
		return map[string]any{"versions": versions}, err
	case "studio_search":
		return deskSearch(ctx, tx, q)
	}
	return nil, errors.New("unknown desk request")
}

func deskSearch(ctx context.Context, tx *sql.Tx, q url.Values) (any, error) {
	term := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if term == "" {
		return nil, errors.New("enter a search term")
	}
	rows, err := tx.QueryContext(ctx, `WITH candidates AS (
 SELECT owner,id,'title' AS kind,title AS content,head_id AS revision FROM desk_pieces WHERE owner=?1
 UNION ALL SELECT owner,id,'passage',text,head_id FROM desk_pieces WHERE owner=?1
 UNION ALL SELECT owner,piece_id,'note',text,revision_id FROM desk_notes WHERE owner=?1
 UNION ALL SELECT owner,piece_id,'version',label||char(10)||text,id FROM desk_versions WHERE owner=?1)
 SELECT p.project_id,p.id,p.title,c.kind,substr(c.content,max(1,instr(lower(c.content),?2)-55),180),c.revision
 FROM candidates c JOIN desk_pieces p ON p.owner=c.owner AND p.id=c.id
 JOIN desk_projects j ON j.owner=p.owner AND j.id=p.project_id
 WHERE p.cut=0 AND j.archived=0 AND (?3='' OR p.project_id=?3) AND instr(lower(c.content),?2)
 ORDER BY p.updated_at DESC LIMIT ?4`, deskOwner, term, q.Get("projectId"), deskLimit(q))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeskMatch{}
	for rows.Next() {
		var m DeskMatch
		if err = rows.Scan(&m.ProjectID, &m.PieceID, &m.Title, &m.Kind, &m.Text, &m.RevisionID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return map[string]any{"matches": out}, rows.Err()
}
