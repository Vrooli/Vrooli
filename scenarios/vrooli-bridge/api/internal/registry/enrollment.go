package registry

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Enrollment is an owner-reviewed identity. A machine locator, provider IP
// and even a node ID alone can survive a new enrollment.
type Enrollment struct {
	MachineID, NodeID string
	Generation        int64
}

// A legacy machine-only lookup can observe a zero generation. Keep that
// comparison exact and never accept zero in a supplied reviewed request.
func (e Enrollment) Valid() bool {
	return e.MachineID != "" && e.MachineID == strings.TrimSpace(e.MachineID) && e.NodeID != "" && e.NodeID == strings.TrimSpace(e.NodeID) && e.Generation >= 0
}

var ErrEnrollmentChanged = errors.New("reviewed enrollment is no longer the exact current machine and node")

type EnrollmentRevoker interface {
	RevokeEnrollment(context.Context, Enrollment) error
}

func (s *service) RevokeEnrollment(ctx context.Context, e Enrollment) error {
	repo, ok := s.repo.(EnrollmentRevoker)
	if !ok {
		return errors.New("registry cannot atomically revoke a reviewed enrollment")
	}
	return repo.RevokeEnrollment(ctx, e)
}

// Scope the durable change in the same SQLite statement as the lineage
// comparison. Retrying after a lost response keeps the original timestamps
// and lets the caller finish any outstanding credential or channel cleanup.
func (s *sqliteRepository) RevokeEnrollment(ctx context.Context, e Enrollment) error {
	if !e.Valid() {
		return ErrEnrollmentChanged
	}
	if err := s.ensureColumns(ctx); err != nil {
		return err
	}
	now := s.clock.Now().UTC().Format(nodeTimeFormat)
	result, err := s.db.ExecContext(ctx, `
UPDATE nodes
SET revoked_at=CASE WHEN revoked_at='' THEN ? ELSE revoked_at END,
    updated_at=CASE WHEN revoked_at='' THEN ? ELSE updated_at END
WHERE id=? AND EXISTS (
 SELECT 1 FROM machines m JOIN machine_node_lineage l ON l.machine_id=m.id
 WHERE m.id=? AND m.lifecycle IN ('active','archived') AND m.enrollment_generation=?
   AND l.node_id=nodes.id AND l.is_current=1 AND l.enrollment_generation=m.enrollment_generation
   AND NOT EXISTS (SELECT 1 FROM machine_node_lineage x WHERE x.is_current=1 AND
    ((x.node_id=l.node_id AND x.machine_id<>m.id) OR (x.machine_id=m.id AND x.node_id<>l.node_id)))
)`, now, now, e.NodeID, e.MachineID, e.Generation)
	if err != nil {
		return fmt.Errorf("revoke reviewed enrollment: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrEnrollmentChanged
	}
	return nil
}

// CloseAccess always tears down the live channel after durable revocation,
// even when the credential store or interactive control plane is unhealthy.
func CloseAccess(ctx context.Context, node string, credentials interface {
	RevokeCredential(context.Context, string) error
}, interactive func(context.Context, string) error, presence interface{ Disconnect(string) int }) error {
	var errs []error
	if credentials != nil {
		if err := credentials.RevokeCredential(ctx, node); err != nil {
			errs = append(errs, fmt.Errorf("revoke credential: %w", err))
		}
	}
	if interactive != nil {
		if err := interactive(ctx, node); err != nil {
			errs = append(errs, fmt.Errorf("revoke interactive channels: %w", err))
		}
	}
	if presence != nil {
		presence.Disconnect(node)
	}
	return errors.Join(errs...)
}
