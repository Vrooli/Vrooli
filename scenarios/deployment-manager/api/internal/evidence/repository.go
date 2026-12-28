package evidence

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"deployment-manager/internal/evidence/conformance"
	"deployment-manager/shared"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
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

	id := uuid.NewString()
	now := time.Now().UTC()
	p := r.placeholder
	_, err = tx.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO deployment_evidence_verdicts
			(id, profile_id, git_commit_hash, target_ramp, target_platform, target_os,
			 device_kind, bridge_node_id, bridge_job_id, disposition, evidence_class, run_id, detail, created_at)
			VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s)`,
			p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11), p(12), p(13), p(14)),
		id, profileID, commit, verdict.Target.Ramp, verdict.Target.Platform, verdict.Target.Os,
		int32(verdict.Target.DeviceKind), optionalString(verdict.Target.BridgeNodeId),
		optionalString(verdict.Target.BridgeJobId), int32(verdict.Disposition), strings.TrimSpace(verdict.EvidenceClass), verdict.RunId,
		verdict.Detail, now,
	)
	if err != nil {
		return fmt.Errorf("insert evidence verdict: %w", err)
	}
	for _, ref := range verdict.Refs {
		if ref == nil {
			return errors.New("evidence references cannot be nil")
		}
		_, err = tx.ExecContext(ctx,
			fmt.Sprintf(`INSERT INTO deployment_evidence_refs
				(verdict_id, producer, artifact_id, kind, checksum, size_bytes, created_at)
				VALUES (%s,%s,%s,%s,%s,%s,%s)`, p(1), p(2), p(3), p(4), p(5), p(6), p(7)),
			id, ref.Producer, ref.ArtifactId, ref.Kind, ref.Checksum, ref.SizeBytes,
			ref.CreatedAt.AsTime(),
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
	if profileID == "" || commit == "" || verdict.RunId == "" {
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
 disposition,evidence_class,run_id,detail,created_at FROM deployment_evidence_verdicts
 WHERE profile_id=%s AND git_commit_hash=%s ORDER BY created_at DESC,id DESC LIMIT %s
 )
 SELECT p.id,p.target_ramp,p.target_platform,p.target_os,p.device_kind,p.bridge_node_id,p.bridge_job_id,
 p.disposition,p.evidence_class,p.run_id,p.detail,
 r.producer,r.artifact_id,r.kind,r.checksum,r.size_bytes,r.created_at
 FROM page p LEFT JOIN deployment_evidence_refs r ON p.id=r.verdict_id
 ORDER BY p.created_at DESC,p.id DESC,r.created_at ASC,r.artifact_id ASC`, p(1), p(2), p(3)), profileID, commit, limit)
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
		var created sql.NullTime
		if err := rows.Scan(&id, &ramp, &platform, &osName, &deviceKind, &nodeID, &jobID, &disposition, &evidenceClass, &runID, &detail,
			&producer, &artifactID, &kind, &checksum, &size, &created); err != nil {
			return nil, fmt.Errorf("scan evidence verdict: %w", err)
		}
		if len(out) == 0 || last != id {
			last = id
			target := &commonv1.EvidenceTarget{Ramp: ramp, Platform: platform, Os: osName, DeviceKind: commonv1.DeviceKind(deviceKind), BridgeNodeId: optionalID(nodeID), BridgeJobId: optionalID(jobID)}
			out = append(out, &commonv1.TargetVerdict{Target: target, Disposition: commonv1.Disposition(disposition), EvidenceClass: evidenceClass, RunId: runID, Detail: detail})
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
