package evidence

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"deployment-manager/internal/evidence/conformance"
	"deployment-manager/shared"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/google/uuid"
)

// Repository is the storage seam for the evidence contract. Implementations
// persist references and verdict metadata only; producers retain the bytes.
type Repository interface {
	Save(context.Context, string, string, *commonv1.TargetVerdict) error
	List(context.Context, string, string, int) ([]*commonv1.TargetVerdict, error)
}

// SQLRepository stores the contract in two normalized tables. The dialect is
// currently either "postgres" ($1 placeholders) or "sqlite" (? placeholders).
// Keeping the placeholder choice explicit makes the storage seam portable while
// the deployment-manager re-platform proceeds.
type SQLRepository struct {
	db          shared.RoutedDBTX
	placeholder func(int) string
}

//go:embed schema.sql
var schemaSQL string

func NewSQLRepository(db shared.RoutedDBTX, dialect string) *SQLRepository {
	placeholder := func(i int) string { return fmt.Sprintf("$%d", i) }
	if strings.EqualFold(dialect, "sqlite") {
		placeholder = func(int) string { return "?" }
	}
	return &SQLRepository{db: db, placeholder: placeholder}
}

func Schema() string { return schemaSQL }

// ErrRunConflict prevents a retried delivery from changing the measured
// outcome, bytes, target or completion time of an existing producer run.
var ErrRunConflict = errors.New("producer run already has a different evidence submission")

func submissionIdentity(profile, commit string, verdict *commonv1.TargetVerdict) (string, string, error) {
	if verdict.GetCompletedAt() == nil {
		// Earlier producers could report multiple targets under a common
		// run ID. Preserve those records without granting candidate identity.
		return uuid.NewString(), "", nil
	}
	key, err := json.Marshal([4]string{profile, commit, verdict.Target.Ramp, verdict.RunId})
	if err != nil {
		return "", "", err
	}
	bytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(verdict)
	if err != nil {
		return "", "", err
	}
	return fmt.Sprintf("observation-%x", sha256.Sum256(key)), fmt.Sprintf("sha256:%x", sha256.Sum256(bytes)), nil
}

func (r *SQLRepository) Save(ctx context.Context, profileID, commit string, verdict *commonv1.TargetVerdict) error {
	if r == nil || r.db == nil {
		return errors.New("evidence repository is not configured")
	}

	if err := validateVerdict(profileID, commit, verdict); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin evidence transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	id, fingerprint, err := submissionIdentity(profileID, commit, verdict)
	if err != nil {
		return fmt.Errorf("fingerprint submitted verdict: %w", err)
	}
	now := time.Now().UTC()
	var completed any
	if timestamp := verdict.GetCompletedAt(); timestamp != nil {
		at := timestamp.AsTime()
		if at.After(now.Add(time.Minute)) {
			return errors.New("evidence observation is in the future")
		}
		completed = at
	}
	p := r.placeholder
	result, err := tx.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO deployment_evidence_verdicts
			(id, profile_id, git_commit_hash, target_ramp, target_platform, target_os,
			 device_kind, bridge_node_id, bridge_job_id, disposition, evidence_class, run_id, detail, created_at,
			 delivery_target_id,architecture,artifact_format,installation_scope,candidate_id,artifact_manifest_digest,
			 completed_at,submission_digest)
			VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s)
			ON CONFLICT(id) DO NOTHING`,
			p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11), p(12), p(13), p(14),
			p(15), p(16), p(17), p(18), p(19), p(20), p(21), p(22)),
		id, profileID, commit, verdict.Target.Ramp, verdict.Target.Platform, verdict.Target.Os,
		int32(verdict.Target.DeviceKind), optionalString(verdict.Target.BridgeNodeId),
		optionalString(verdict.Target.BridgeJobId), int32(verdict.Disposition), strings.TrimSpace(verdict.EvidenceClass), verdict.RunId,
		verdict.Detail, now, verdict.Target.DeliveryTargetId, verdict.Target.Architecture, verdict.Target.Format,
		verdict.Target.InstallationScope, verdict.CandidateId, verdict.ArtifactManifestDigest, completed, fingerprint,
	)
	if err != nil {
		return fmt.Errorf("insert evidence verdict: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check inserted verdict: %w", err)
	}
	if rows == 0 {
		var previous string
		if err := tx.QueryRowContext(ctx, "SELECT submission_digest FROM deployment_evidence_verdicts WHERE id="+p(1), id).Scan(&previous); err != nil {
			return fmt.Errorf("read previous submission digest: %w", err)
		}
		if previous == "" || previous != fingerprint {
			return ErrRunConflict
		}
		// The earlier submission committed every reference in the same transaction.
		return nil
	}
	for ordinal, ref := range verdict.Refs {
		if ref == nil {
			return errors.New("evidence references cannot be nil")
		}
		_, err = tx.ExecContext(ctx,
			fmt.Sprintf(`INSERT INTO deployment_evidence_refs
				(verdict_id, producer, artifact_id, kind, checksum, size_bytes, created_at,ordinal)
				VALUES (%s,%s,%s,%s,%s,%s,%s,%s)`, p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8)),
			id, ref.Producer, ref.ArtifactId, ref.Kind, ref.Checksum, ref.SizeBytes,
			ref.CreatedAt.AsTime(), ordinal,
		)
		if err != nil {
			return fmt.Errorf("insert evidence reference: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit evidence transaction: %w", err)
	}
	return nil
}

func validateVerdict(profileID, commit string, verdict *commonv1.TargetVerdict) error {
	if verdict == nil || verdict.Target == nil {
		return errors.New("target verdict and target are required")
	}
	if violations := conformance.Validate(verdict); len(violations) > 0 {
		return fmt.Errorf("invalid target verdict: %w", violations[0])
	}
	if strings.TrimSpace(profileID) == "" || strings.TrimSpace(commit) == "" || verdict.RunId == "" {
		return errors.New("profile, commit, and run_id are required")
	}
	return nil
}

func (r *SQLRepository) List(ctx context.Context, profileID, commit string, limit int) ([]*commonv1.TargetVerdict, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("evidence repository is not configured")
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	p := r.placeholder
	// Limit the verdicts before joining their references. One query keeps an
	// entire page consistent and avoids waiting for a second SQLite connection.
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`WITH page AS (
 SELECT id,target_ramp,target_platform,target_os,device_kind,bridge_node_id,bridge_job_id,
 disposition,evidence_class,run_id,detail,created_at,delivery_target_id,architecture,artifact_format,
 installation_scope,candidate_id,artifact_manifest_digest,completed_at,
 COALESCE(completed_at,created_at) AS observed_at,
 CASE WHEN disposition=%d THEN 1 ELSE 0 END AS passed
 FROM deployment_evidence_verdicts WHERE profile_id=%s AND git_commit_hash=%s
 ORDER BY observed_at DESC,passed ASC,id DESC LIMIT %s
 )
 SELECT p.id,p.target_ramp,p.target_platform,p.target_os,p.device_kind,p.bridge_node_id,p.bridge_job_id,
 p.disposition,p.evidence_class,p.run_id,p.detail,p.delivery_target_id,p.architecture,p.artifact_format,
 p.installation_scope,p.candidate_id,p.artifact_manifest_digest,p.completed_at,
 r.producer,r.artifact_id,r.kind,r.checksum,r.size_bytes,r.created_at
 FROM page p LEFT JOIN deployment_evidence_refs r ON p.id=r.verdict_id
 ORDER BY p.observed_at DESC,p.passed ASC,p.id DESC,r.ordinal ASC,r.created_at ASC,r.artifact_id ASC`, commonv1.Disposition_DISPOSITION_PASSED, p(1), p(2), p(3)), profileID, commit, limit)
	if err != nil {
		return nil, fmt.Errorf("list evidence verdicts: %w", err)
	}
	defer rows.Close()
	var out []*commonv1.TargetVerdict
	var last string
	for rows.Next() {
		var id, ramp, platform, osName, evidenceClass, runID, detail string
		var deviceKind, disposition int32
		var nodeID, jobID, producer, artifactID, kind, checksum sql.NullString
		var size sql.NullInt64
		var deliveryID, architecture, format, scope, candidateID, manifest string
		var created, completed sql.NullTime
		if err := rows.Scan(&id, &ramp, &platform, &osName, &deviceKind, &nodeID, &jobID, &disposition, &evidenceClass, &runID, &detail,
			&deliveryID, &architecture, &format, &scope, &candidateID, &manifest, &completed, &producer, &artifactID, &kind, &checksum, &size, &created); err != nil {
			return nil, fmt.Errorf("scan evidence verdict: %w", err)
		}
		if len(out) == 0 || last != id {
			last = id
			target := &commonv1.EvidenceTarget{Ramp: ramp, Platform: platform, Os: osName, DeviceKind: commonv1.DeviceKind(deviceKind), BridgeNodeId: optionalID(nodeID), BridgeJobId: optionalID(jobID)}
			target.DeliveryTargetId, target.Architecture, target.Format, target.InstallationScope = deliveryID, architecture, format, scope
			record := &commonv1.TargetVerdict{Target: target, Disposition: commonv1.Disposition(disposition), EvidenceClass: evidenceClass, RunId: runID, Detail: detail, CandidateId: candidateID, ArtifactManifestDigest: manifest}
			if completed.Valid {
				record.CompletedAt = timestamppb.New(completed.Time)
			}
			out = append(out, record)
		}
		if producer.Valid {
			verdict := out[len(out)-1]
			verdict.Refs = append(verdict.Refs, &commonv1.EvidenceRef{Producer: producer.String, ArtifactId: artifactID.String, Kind: kind.String, Checksum: checksum.String, SizeBytes: size.Int64, CreatedAt: timestamppb.New(created.Time)})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate evidence verdicts: %w", err)
	}
	return out, nil
}

func optionalID(id sql.NullString) *string {
	if !id.Valid {
		return nil
	}
	return &id.String
}

func optionalString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}
