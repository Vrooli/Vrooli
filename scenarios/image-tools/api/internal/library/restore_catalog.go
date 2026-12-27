package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

func (s *restoreState) applyCatalog(ctx context.Context, tx *sql.Tx) error {
	if err := requireEmpty(ctx, tx, s.Library); err != nil {
		return err
	}
	ids, err := destinationIDs(ctx, tx, s.Library)
	if err != nil {
		return err
	}
	if err := s.each(ctx, func(row archiveRow) error {
		if err := ids.translate(ctx, tx, s, row); err != nil {
			return err
		}
		return s.apply(ctx, tx, row)
	}); err != nil {
		return err
	}
	for picture, head := range s.heads {
		if s.parents[head] != picture {
			return ErrInvalid
		}
	}
	return s.checkRevisions()
}

// A parent can arrive later in the stream. Resolve once the whole revision
// set is known, rejecting cycles and history edges across pictures.
func (s *restoreState) checkRevisions() error {
	visited := map[string]bool{}
	for revision, picture := range s.parents {
		var path []string
		for id := revision; id != ""; id = s.previous[id] {
			if s.parents[id] != picture {
				return ErrInvalid
			}
			if done, seen := visited[id]; seen {
				if !done {
					return ErrInvalid
				}
				break
			}
			visited[id] = false
			path = append(path, id)
		}
		for _, id := range path {
			visited[id] = true
		}
	}
	return nil
}

func (row archiveRow) matchesSchema() bool {
	spec, ok := archiveSpecs[row.Table]
	if !ok || len(spec.cols) != len(row.Fields) {
		return false
	}
	for _, name := range spec.cols {
		if _, ok := row.Fields[name]; !ok {
			return false
		}
	}
	return true
}

func (s *restoreState) apply(ctx context.Context, tx *sql.Tx, row archiveRow) error {
	spec := archiveSpecs[row.Table]
	if row.Table == "photo_source_folder" {
		exists, err := s.folder(ctx, tx, row)
		if exists || err != nil {
			return err
		}
	}
	if err := s.prepareRow(row); err != nil {
		return err
	}
	if err := row.references(s.Library, func(ref string) (string, error) {
		m := s.media[digestOf([]byte(ref))]
		if m == nil {
			return "", ErrInvalid
		}
		return m.key, nil
	}); err != nil {
		return err
	}
	row.Fields["library_id"], row.Fields["owner_key"] = s.Library, s.owner
	args := make([]any, len(spec.cols))
	for i, k := range spec.cols {
		args[i] = row.Fields[k]
	}
	if _, err := tx.ExecContext(ctx, spec.insert, args...); err != nil {
		return ErrInvalid
	}
	if row.Table == "photo_asset" {
		return enqueueAnalysis(ctx, tx, s.Library, row.text("id"))
	}
	return nil
}

func (s *restoreState) folder(ctx context.Context, tx *sql.Tx, row archiveRow) (bool, error) {
	id := row.text("id")
	var existing string
	err := tx.QueryRowContext(ctx, "SELECT id FROM photo_source_folder WHERE library_id=? AND label=?", s.Library, row.text("label")).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		s.folders[id] = id
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.folders[id] = existing
	return true, nil
}

func (s *restoreState) prepareRow(row archiveRow) error {
	switch row.Table {
	case "photo_asset_location":
		id := s.folders[row.text("source_folder_id")]
		if id == "" {
			return ErrInvalid
		}
		row.Fields["source_folder_id"] = id
	case "photo_asset":
		return s.asset(row)
	case "photo_album":
		s.Albums++
	case "photo_subject":
		s.Subjects++
	default:
		if strings.HasPrefix(row.Table, "step_") {
			return s.step(row)
		}
	}
	return nil
}

func (s *restoreState) validPicture(kind, photo string) bool {
	if kind == "tool" && photo == "" {
		return true
	}
	return s.assets[photo]
}

func (s *restoreState) step(row archiveRow) error {
	id, pic := row.text("id"), row.text("picture_id")
	switch row.Table {
	case "step_picture":
		photo := row.text("photo_id")
		if id == "" || !s.validPicture(row.text("kind"), photo) {
			return ErrInvalid
		}
		s.heads[id] = row.text("head")
	case "step_revision":
		if s.heads[pic] == "" || id == "" {
			return ErrInvalid
		}
		s.parents[id], s.previous[id] = pic, row.text("parent_id")
		s.Steps++
	case "step_alias":
		if s.heads[pic] == "" {
			return ErrInvalid
		}
	default:
		return s.result(row)
	}
	return nil
}

func (s *restoreState) result(row archiveRow) error {
	if row.Table != "step_result" && s.parents[row.text("revision_id")] == "" {
		return ErrInvalid
	}
	switch row.Table {
	case "step_annotation":
		if !json.Valid([]byte(row.text("value"))) {
			return ErrInvalid
		}
	case "step_run":
		if row.text("status") == "running" {
			row.Fields["status"] = "stale"
		}
	case "step_result":
		row.Fields["job_id"] = ""
		fallthrough
	case "step_pick":
		// A restored rendition is history, never a reusable cache hit.
		row.Fields["recipe"] = restoredRecipe(s.Library, row.text("recipe"))
	}
	return nil
}

func (s *restoreState) asset(row archiveRow) error {
	id := row.text("id")
	m := s.media[digestOf([]byte(row.text("blob_ref")))]
	if id == "" || m == nil || m.mime != row.text("media_type") {
		return ErrInvalid
	}
	var facts map[string]string
	if json.Unmarshal([]byte(row.text("facts_json")), &facts) != nil || facts == nil {
		return ErrInvalid
	}
	if requiresPrivate(facts) {
		row.Fields["private"] = 1
	}
	clean := restoredFacts(facts)
	m.mark.Apply(clean)
	data, _ := json.Marshal(clean)
	row.Fields["facts_json"] = string(data)
	s.assets[id] = true
	s.Assets++
	return nil
}

// Preserve restrictions. A backup cannot grant its destination agreement,
// sales rights, an adult exception, or a clean classification.
func restoredFacts(facts map[string]string) map[string]string {
	clean := map[string]string{"picture.made": facts["picture.made"], "person.agreed": "no", "person.agreed_sexual": "no", "person.real": "maybe", "person.young": "unseen", "picture.sexual": "unseen", "source.sell": "ask", "model.sell": "ask", "model.host": "ask"}
	for _, k := range []string{"source.sell", "model.sell", "model.host"} {
		if facts[k] == "no" {
			clean[k] = "no"
		}
	}
	for _, k := range []string{"picture.private", "picture.sexual", "person.young", "person.real", "model.adult"} {
		if facts[k] == "yes" {
			clean[k] = "yes"
		}
	}
	if facts["picture.sexual"] == "maybe" {
		clean["picture.sexual"] = "maybe"
	}
	return clean
}
