package commitments

import (
	"context"

	"github.com/vrooli/api-core/database"
)

// ShareDetails is the limited input to the sharing policy. Owner-only text
// is never read from this query or carried into a viewer projection.
type ShareDetails struct {
	PromisedBoundary string
	Timezone         string
	State            string
	UpdatedAt        int64
}

func ReadShareDetails(ctx context.Context, db database.SQLExecutor, id string) (ShareDetails, error) {
	var details ShareDetails
	err := db.QueryRowContext(ctx, `SELECT promised_boundary,timezone,state,updated_at FROM commitments WHERE id=?`, id).
		Scan(&details.PromisedBoundary, &details.Timezone, &details.State, &details.UpdatedAt)
	return details, err
}

type ShareRevision struct {
	PromisedBoundary string
	CreatedAt        int64
}

func ReadShareRevisions(ctx context.Context, db database.SQLExecutor, id string) ([]ShareRevision, error) {
	rows, err := db.QueryContext(ctx, `SELECT promised_boundary,created_at FROM commitment_revisions WHERE commitment_id=? ORDER BY revision DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var revisions []ShareRevision
	for rows.Next() {
		var revision ShareRevision
		if err := rows.Scan(&revision.PromisedBoundary, &revision.CreatedAt); err != nil {
			return nil, err
		}
		revisions = append(revisions, revision)
	}
	return revisions, rows.Err()
}
