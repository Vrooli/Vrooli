package releases

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	ledger "deployment-manager/internal/releases"
)

type PredecessorQuery struct {
	ProfileID, Channel, DestinationRevisionID string
	Commit, ArtifactDigest                    string
	Targets                                   []string
	Scenario                                  string
	Preview                                   *CloudUpdatePreview
}

// PredecessorConflict is a safe diagnostic for a review that cannot select
// the serving build. Database and transport errors stay internal.
type PredecessorConflict string

func (e PredecessorConflict) Error() string { return string(e) }

// PublishedPredecessor filters against the whole history before taking the
// most recent publication. An exact owner publication closed without local
// promotion is a comparison baseline only after the preview confirms it.
func (r *SQLRepository) PublishedPredecessor(ctx context.Context, q PredecessorQuery) (*Release, error) {
	existingCloud, err := r.existingCloudDestination(ctx, q)
	if err != nil {
		return nil, err
	}
	targets, err := json.Marshal(q.Targets)
	if err != nil {
		return nil, err
	}
	row := r.db.QueryRowContext(ctx, `WITH `+ledger.DeploymentScopes+releaseSelect+`
 JOIN release_scopes s ON s.id=r.id
 WHERE r.profile_id=$1 AND r.channel=$2 AND (r.status='published' OR
   ($7 AND r.status='failed' AND o.status='failed' AND EXISTS (
     SELECT 1 FROM release_operation_cloud_steps c WHERE c.operation_id=o.id
       AND c.publication_closure_json IS NOT NULL
       AND (c.recovery_state='awaiting_human_recovery' OR c.state IN ('closed_unverified','closed_direct')))))
   AND s.scope=CASE WHEN $3='' THEN '' ELSE (SELECT scope FROM destination_scopes WHERE destination_revision_id=$3) END
   AND (r.git_commit_hash<>$4 OR COALESCE(r.artifact_digest,'')<>$5)
   AND (SELECT count(*) FROM release_platforms p WHERE p.release_id=r.id)=json_array_length($6)
   AND NOT EXISTS (SELECT 1 FROM release_platforms p WHERE p.release_id=r.id AND p.platform NOT IN (SELECT value FROM json_each($6)))
 ORDER BY COALESCE(r.published_at,r.created_at) DESC,r.id DESC LIMIT 1`,
		q.ProfileID, q.Channel, q.DestinationRevisionID, q.Commit, q.ArtifactDigest, string(targets), existingCloud)
	item, err := scanReleaseFields(row)
	if err == sql.ErrNoRows {
		if existingCloud {
			return nil, PredecessorConflict("This server has no matching publication history. Restore the release and review records, then prepare again")
		}
		return nil, nil
	}
	if err == nil && existingCloud {
		if err := r.verifyCloudPredecessor(ctx, q, item); err != nil {
			return nil, err
		}
	}
	return item, err
}

// An existing cloud destination names an actual deployment. The local
// ledger may be empty after importing it. A cloud-provision revision
// instead describes a planned order with no assigned deployment.
func (r *SQLRepository) existingCloudDestination(ctx context.Context, q PredecessorQuery) (bool, error) {
	if q.DestinationRevisionID == "" {
		return false, nil
	}
	d, err := r.GetDestinationRevision(ctx, q.DestinationRevisionID)
	if err != nil {
		return false, err
	}
	if d.Revision.Channel != q.Channel {
		return false, errors.New("predecessor destination does not match channel")
	}
	if !strings.EqualFold(d.Revision.Kind, "cloud") {
		return false, nil
	}
	if d.Revision.Kind != "cloud" || q.Preview == nil || q.Preview.DeploymentID != d.Revision.DestinationID {
		return false, PredecessorConflict("The current deployment is unverified. Refresh the cloud update preview and prepare again")
	}
	return true, nil
}

// The artifact manifest belongs to the signed candidate. S2C identifies the
// serving release and bundle separately in its publication and deployment.
func (r *SQLRepository) verifyCloudPredecessor(ctx context.Context, q PredecessorQuery, item *Release) error {
	var err error
	item.Platforms, err = r.listPlatforms(ctx, item.ID)
	if err != nil {
		return err
	}
	saved, err := loadCloudPublication(ctx, r, item)
	if err != nil {
		return PredecessorConflict("The saved deployment receipt is missing or inconsistent. Reconcile the server's operation and prepare again")
	}
	publications, err := r.ListPublicationReceipts(ctx, item.ID)
	if err != nil {
		return err
	}
	if len(publications) != 1 || !saved.matches(item, publications[0]) || saved.Receipt.ScenarioID != q.Scenario {
		return PredecessorConflict("The publication and deployment receipts do not identify the same build. Reconcile the server's publication history and prepare again")
	}
	if item.Status == StatusFailed && !saved.confirmedClosure(item) {
		return PredecessorConflict("The saved closure does not identify this deployment. Reconcile the server's publication history and prepare again")
	}
	return saved.verifyServingBuild(q.Preview)
}

func (saved *cloudPublication) verifyServingBuild(preview *CloudUpdatePreview) error {
	if saved.Receipt.DeploymentID != preview.DeploymentID || saved.Receipt.TargetKey != preview.TargetID {
		return PredecessorConflict("The preview names a different cloud target. Select the current server and prepare again")
	}
	if !verifiedCloudDigest(preview.CurrentReleaseDigest, saved.Receipt.ReleaseDigest) {
		return PredecessorConflict("The server's current release differs from the saved publication. Reconcile its deployment history and prepare again")
	}
	if !verifiedCloudDigest(preview.CurrentBundleSHA256, saved.Receipt.BundleSHA256) {
		return PredecessorConflict("The server's current bundle differs from the saved deployment receipt. Reconcile its deployment history and prepare again")
	}
	return nil
}

func verifiedCloudDigest(current, saved string) bool {
	value := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(current)), "sha256:")
	_, err := hex.DecodeString(value)
	return len(value) == 64 && err == nil && sameCloudDigest(current, saved)
}
