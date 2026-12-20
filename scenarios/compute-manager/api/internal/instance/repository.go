package instance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type Record struct {
	ID, Provider, ProviderInstanceID, State, Region, Size, Image, Address string
	SSHUser                                                               string
	SSHPort                                                               int
	BridgeMachineID, Tenant, ReservationID                                string
	DisplayName, AdoptionState, CredentialStepRef, SpendIdempotencyKey    string
	AdoptionAttemptKey, BridgeOnboardingOpID, AdoptionEvidenceStatus      string
	AdoptionEvidenceObservedAt                                            time.Time
	AdoptionEvidenceVerified                                              bool
	ExpiresAt, CreatedAt, RunningAt, DestroyedAt                          time.Time
}

// AdoptionEvidence stores only the non-secret identity and status read back
// from Bridge after a request-scoped first-touch operation.

type Repository struct {
	DB interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

// InsertRental creates the initial expiry record in the same transaction
// as the reservation and intent. A colliding provider ID must never update
// some other tenant's machine.
func (r Repository) InsertRental(ctx context.Context, item Record) error {
	return r.write(ctx, item, true)
}

func (r Repository) Save(ctx context.Context, item Record) error {
	return r.write(ctx, item, false)
}

func (r Repository) write(ctx context.Context, item Record, initial bool) error {
	statement := `INSERT INTO instances (id,provider,provider_instance_id,state,region,size,image,address,ssh_user,ssh_port,bridge_machine_id,tenant,reservation_id,spend_idempotency_key,expires_at,created_at,running_at,destroyed_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	if !initial {
		statement += ` ON CONFLICT(id) DO UPDATE SET state=excluded.state,address=excluded.address,ssh_user=excluded.ssh_user,ssh_port=excluded.ssh_port,bridge_machine_id=excluded.bridge_machine_id,reservation_id=excluded.reservation_id,spend_idempotency_key=excluded.spend_idempotency_key,expires_at=excluded.expires_at,running_at=excluded.running_at,destroyed_at=excluded.destroyed_at`
	}
	_, err := r.DB.ExecContext(ctx, statement, item.ID, item.Provider, item.ProviderInstanceID, item.State, item.Region, item.Size, item.Image, item.Address, item.SSHUser, item.SSHPort, item.BridgeMachineID, item.Tenant, item.ReservationID, item.SpendIdempotencyKey, format(item.ExpiresAt), format(item.CreatedAt), format(item.RunningAt), format(item.DestroyedAt))
	if err != nil {
		return err
	}
	if item.Provider == "adopted-vps" {
		_, err = r.DB.ExecContext(ctx, `INSERT INTO adopted_vps_instances(instance_id,display_name,adoption_state,credential_step_ref,evidence_verified,spend_idempotency_key,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(instance_id) DO UPDATE SET display_name=excluded.display_name,adoption_state=excluded.adoption_state,credential_step_ref=excluded.credential_step_ref,evidence_verified=excluded.evidence_verified,spend_idempotency_key=excluded.spend_idempotency_key,updated_at=excluded.updated_at`, item.ID, item.DisplayName, item.AdoptionState, item.CredentialStepRef, item.AdoptionEvidenceVerified, item.SpendIdempotencyKey, format(time.Now().UTC()))
		if err != nil {
			return err
		}
		_, err = r.DB.ExecContext(ctx, `INSERT INTO adopted_vps_first_touch(instance_id,idempotency_key,bridge_onboarding_op_id,evidence_status,evidence_observed_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(instance_id) DO UPDATE SET idempotency_key=excluded.idempotency_key,bridge_onboarding_op_id=excluded.bridge_onboarding_op_id,evidence_status=excluded.evidence_status,evidence_observed_at=excluded.evidence_observed_at,updated_at=excluded.updated_at`, item.ID, item.AdoptionAttemptKey, item.BridgeOnboardingOpID, item.AdoptionEvidenceStatus, format(item.AdoptionEvidenceObservedAt), format(time.Now().UTC()))
	}
	return err
}

func (r Repository) Get(ctx context.Context, id string) (Record, error) {
	var item Record
	var expires, created, running, destroyed string
	var evidenceObserved, adoptionSpendKey string
	err := r.DB.QueryRowContext(ctx, `SELECT i.id,i.provider,i.provider_instance_id,i.state,i.region,i.size,i.image,i.address,i.ssh_user,i.ssh_port,i.bridge_machine_id,i.tenant,i.reservation_id,i.spend_idempotency_key,i.expires_at,i.created_at,i.running_at,i.destroyed_at,COALESCE(a.display_name,''),COALESCE(a.adoption_state,''),COALESCE(a.credential_step_ref,''),COALESCE(a.evidence_verified,FALSE),COALESCE(a.spend_idempotency_key,''),COALESCE(f.idempotency_key,''),COALESCE(f.bridge_onboarding_op_id,''),COALESCE(f.evidence_status,''),COALESCE(f.evidence_observed_at,'') FROM instances i LEFT JOIN adopted_vps_instances a ON a.instance_id=i.id LEFT JOIN adopted_vps_first_touch f ON f.instance_id=i.id WHERE i.id=?`, id).Scan(&item.ID, &item.Provider, &item.ProviderInstanceID, &item.State, &item.Region, &item.Size, &item.Image, &item.Address, &item.SSHUser, &item.SSHPort, &item.BridgeMachineID, &item.Tenant, &item.ReservationID, &item.SpendIdempotencyKey, &expires, &created, &running, &destroyed, &item.DisplayName, &item.AdoptionState, &item.CredentialStepRef, &item.AdoptionEvidenceVerified, &adoptionSpendKey, &item.AdoptionAttemptKey, &item.BridgeOnboardingOpID, &item.AdoptionEvidenceStatus, &evidenceObserved)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, sql.ErrNoRows
	}
	if err != nil {
		return Record{}, fmt.Errorf("get instance: %w", err)
	}
	item.ExpiresAt = parse(expires)
	item.CreatedAt = parse(created)
	item.RunningAt = parse(running)
	item.DestroyedAt = parse(destroyed)
	item.AdoptionEvidenceObservedAt = parse(evidenceObserved)
	if item.SpendIdempotencyKey == "" {
		item.SpendIdempotencyKey = adoptionSpendKey
	}
	return item, nil
}

func (r Repository) List(ctx context.Context) ([]Record, error) {
	return r.list(ctx, "", nil)
}

func (r Repository) ListOwned(ctx context.Context, owner string) ([]Record, error) {
	return r.list(ctx, " WHERE i.tenant=?", []any{owner})
}

func (r Repository) list(ctx context.Context, filter string, args []any) ([]Record, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT i.id,i.provider,i.provider_instance_id,i.state,i.region,i.size,i.image,i.address,i.ssh_user,i.ssh_port,i.bridge_machine_id,i.tenant,i.reservation_id,i.spend_idempotency_key,i.expires_at,i.created_at,i.running_at,i.destroyed_at,COALESCE(a.display_name,''),COALESCE(a.adoption_state,''),COALESCE(a.credential_step_ref,''),COALESCE(a.evidence_verified,FALSE),COALESCE(a.spend_idempotency_key,''),COALESCE(f.idempotency_key,''),COALESCE(f.bridge_onboarding_op_id,''),COALESCE(f.evidence_status,''),COALESCE(f.evidence_observed_at,'') FROM instances i LEFT JOIN adopted_vps_instances a ON a.instance_id=i.id LEFT JOIN adopted_vps_first_touch f ON f.instance_id=i.id`+filter+` ORDER BY i.created_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Record{}
	for rows.Next() {
		var item Record
		var expires, created, running, destroyed, evidenceObserved, adoptionSpendKey string
		if err := rows.Scan(&item.ID, &item.Provider, &item.ProviderInstanceID, &item.State, &item.Region, &item.Size, &item.Image, &item.Address, &item.SSHUser, &item.SSHPort, &item.BridgeMachineID, &item.Tenant, &item.ReservationID, &item.SpendIdempotencyKey, &expires, &created, &running, &destroyed, &item.DisplayName, &item.AdoptionState, &item.CredentialStepRef, &item.AdoptionEvidenceVerified, &adoptionSpendKey, &item.AdoptionAttemptKey, &item.BridgeOnboardingOpID, &item.AdoptionEvidenceStatus, &evidenceObserved); err != nil {
			return nil, err
		}
		item.ExpiresAt = parse(expires)
		item.CreatedAt = parse(created)
		item.RunningAt = parse(running)
		item.DestroyedAt = parse(destroyed)
		item.AdoptionEvidenceObservedAt = parse(evidenceObserved)
		if item.SpendIdempotencyKey == "" {
			item.SpendIdempotencyKey = adoptionSpendKey
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func format(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func parse(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, value)
	return t
}
