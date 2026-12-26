package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (r *SQLRepository) CreateSavedSearch(ctx context.Context, owner, lib, label, query, sort, subjectID string, review AssetReviewFilter, filters StructuralAssetFilter) (SavedSearch, error) {
	view := PortableSavedView{Label: label, Query: query, Sort: sort, ReviewFilters: review, StructuralFilters: filters}
	if err := normalizeSavedView(&view); err != nil {
		return SavedSearch{}, err
	}
	subjectID = strings.TrimSpace(subjectID)
	return withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) (SavedSearch, error) {
		if subjectID != "" {
			if _, err := subjectInLibrary(ctx, tx, lib, subjectID); err != nil {
				return SavedSearch{}, err
			}
		}
		return view.save(ctx, tx, lib, subjectID, false)
	})
}

// The wire format uses an empty ID for an unconstrained view. SQLite needs
// NULL so the subject foreign key applies only to filters that name a subject.
func (v PortableSavedView) save(ctx context.Context, tx *sql.Tx, lib, subjectID string, merge bool) (SavedSearch, error) {
	reviews, err := json.Marshal(v.ReviewFilters)
	if err != nil {
		return SavedSearch{}, err
	}
	filters, err := json.Marshal(v.StructuralFilters)
	if err != nil {
		return SavedSearch{}, err
	}
	stamp := time.Now().UTC().Format(timestampFormat)
	result, err := scanSavedSearch(tx.QueryRowContext(ctx, `INSERT INTO photo_saved_search
(id,library_id,label,label_key,query_text,sort_order,subject_id,review_filters_json,structural_filters_json,created_at,updated_at)
VALUES(?,?,?,?,?,?,NULLIF(?,''),?,?,?,?)
ON CONFLICT(library_id,label_key) DO UPDATE SET label=excluded.label,query_text=excluded.query_text,
sort_order=excluded.sort_order,subject_id=excluded.subject_id,review_filters_json=excluded.review_filters_json,
structural_filters_json=excluded.structural_filters_json,updated_at=excluded.updated_at WHERE ?
RETURNING id,library_id,label,query_text,sort_order,COALESCE(subject_id,''),review_filters_json,structural_filters_json,created_at,updated_at`,
		uuid.NewString(), lib, v.Label, transferLabelKey(v.Label), v.Query, v.Sort, subjectID, string(reviews), string(filters), stamp, stamp, merge))
	if err == sql.ErrNoRows {
		return SavedSearch{}, ErrAlreadyExists
	}
	return result, err
}
