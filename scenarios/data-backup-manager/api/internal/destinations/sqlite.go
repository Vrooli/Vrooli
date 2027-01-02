package destinations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"

	"data-backup-manager/internal/destinationreadiness"
	"github.com/vrooli/api-core/schedule"

	"github.com/google/uuid"
)

// SQLExecutor is the shared database surface sqliteRepository depends on.
// Both *sql.DB (repository unit tests via testutil/db.NewSQLite) and
// *database.RoutedDB (production) satisfy it.
type sqliteRepository struct {
	db    database.SQLExecutor
	clock schedule.Clock
}

// NewSQLiteRepository constructs the production Repository.
func NewSQLiteRepository(db database.SQLExecutor, clk schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clk}
}

// Compile-time guarantee.
var _ Repository = (*sqliteRepository)(nil)

const destTimeFormat = time.RFC3339Nano

const (
	insertDestSQL = `
		INSERT INTO destinations (id, name, backend_kind, location, relative_path, repository_location, cap_bytes, cap_policy, encryption_algorithm, provisioning_state, secret_ref, device_path, device_mountpoint, device_label, device_filesystem, device_total_bytes, device_model, device_serial, device_uuid, device_observed_at, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`
	updateDestSQL = `
UPDATE destinations
SET location = ?, relative_path = ?, repository_location = ?, cap_bytes = ?, cap_policy = ?, encryption_algorithm = ?, provisioning_state = ?, secret_ref = ?,
    device_path = ?, device_mountpoint = ?, device_label = ?, device_filesystem = ?,
    device_total_bytes = ?, device_model = ?, device_serial = ?, device_uuid = ?,
    device_observed_at = ?, updated_at = ?
WHERE id = ?
`
	selectDestByIDSQL = `
	SELECT id, name, backend_kind, location, relative_path, repository_location, cap_bytes, cap_policy, encryption_algorithm, provisioning_state, secret_ref, device_path, device_mountpoint, device_label, device_filesystem, device_total_bytes, device_model, device_serial, device_uuid, device_observed_at, created_at, updated_at
FROM destinations WHERE id = ?
`
	selectDestByNameSQL = `
	SELECT id, name, backend_kind, location, relative_path, repository_location, cap_bytes, cap_policy, encryption_algorithm, provisioning_state, secret_ref, device_path, device_mountpoint, device_label, device_filesystem, device_total_bytes, device_model, device_serial, device_uuid, device_observed_at, created_at, updated_at
FROM destinations WHERE name = ?
`
	listDestsSQL = `
	SELECT id, name, backend_kind, location, relative_path, repository_location, cap_bytes, cap_policy, encryption_algorithm, provisioning_state, secret_ref, device_path, device_mountpoint, device_label, device_filesystem, device_total_bytes, device_model, device_serial, device_uuid, device_observed_at, created_at, updated_at
FROM destinations
ORDER BY name ASC
LIMIT ?
`
	deleteDestSQL        = `DELETE FROM destinations WHERE id = ?`
	deleteMeasurementSQL = `DELETE FROM destination_measurements WHERE destination_id = ?`
	saveMeasurementSQL   = `
INSERT INTO destination_measurements (destination_id, size_bytes, blob_count, free_bytes, measured_at, damage, damage_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(destination_id) DO UPDATE SET size_bytes = excluded.size_bytes, blob_count = excluded.blob_count,
  free_bytes = excluded.free_bytes, measured_at = excluded.measured_at, damage = excluded.damage, damage_at = excluded.damage_at
`
	selectMeasurementSQL = `
SELECT size_bytes, blob_count, free_bytes, measured_at, damage, damage_at FROM destination_measurements WHERE destination_id = ?
`
	saveMaintenanceSQL = `
INSERT INTO destination_measurements (destination_id, cleaned_at, clean_seen_at, clean_held) VALUES (?, ?, ?, ?)
ON CONFLICT(destination_id) DO UPDATE SET cleaned_at = excluded.cleaned_at, clean_seen_at = excluded.clean_seen_at, clean_held = excluded.clean_held
`
	selectMaintenanceSQL = `SELECT cleaned_at, clean_seen_at, clean_held FROM destination_measurements WHERE destination_id = ?`
	saveOpeningSQL       = `
INSERT INTO destination_measurements (destination_id, opening_ms) VALUES (?, ?)
ON CONFLICT(destination_id) DO UPDATE SET opening_ms = excluded.opening_ms
`
	selectOpeningSQL = `SELECT opening_ms FROM destination_measurements WHERE destination_id = ?`
)

func (s *sqliteRepository) Create(ctx context.Context, d Destination) (Destination, error) {
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	now := s.clock.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	if d.UpdatedAt.IsZero() {
		d.UpdatedAt = d.CreatedAt
	}
	if d.ProvisioningState == "" {
		d.ProvisioningState = ProvisioningReady
	}
	_, err := s.db.ExecContext(ctx, insertDestSQL,
		d.ID, d.Name, string(d.BackendKind), d.Location, d.RelativePath, d.RepositoryLocation, d.CapBytes, string(d.CapPolicy),
		d.EncryptionAlgorithm, d.ProvisioningState, d.SecretRef,
		identityPath(d.DeviceIdentity), identityMountpoint(d.DeviceIdentity), identityLabel(d.DeviceIdentity), identityFilesystem(d.DeviceIdentity), identityTotalBytes(d.DeviceIdentity), identityModel(d.DeviceIdentity), identitySerial(d.DeviceIdentity), identityUUID(d.DeviceIdentity), formatTime(d.DeviceIdentityObservedAt),
		d.CreatedAt.Format(destTimeFormat), d.UpdatedAt.Format(destTimeFormat),
	)
	if err != nil {
		return Destination{}, fmt.Errorf("insert destination %q: %w", d.Name, err)
	}
	return d, nil
}

func (s *sqliteRepository) Update(ctx context.Context, d Destination) (Destination, error) {
	d.UpdatedAt = s.clock.Now().UTC()
	if d.ProvisioningState == "" {
		d.ProvisioningState = ProvisioningReady
	}
	_, err := s.db.ExecContext(ctx, updateDestSQL,
		d.Location, d.RelativePath, d.RepositoryLocation, d.CapBytes, string(d.CapPolicy), d.EncryptionAlgorithm, d.ProvisioningState, d.SecretRef,
		identityPath(d.DeviceIdentity), identityMountpoint(d.DeviceIdentity), identityLabel(d.DeviceIdentity), identityFilesystem(d.DeviceIdentity), identityTotalBytes(d.DeviceIdentity), identityModel(d.DeviceIdentity), identitySerial(d.DeviceIdentity), identityUUID(d.DeviceIdentity), formatTime(d.DeviceIdentityObservedAt),
		d.UpdatedAt.Format(destTimeFormat), d.ID,
	)
	if err != nil {
		return Destination{}, fmt.Errorf("update destination %q: %w", d.ID, err)
	}
	return d, nil
}

func (s *sqliteRepository) GetByID(ctx context.Context, id string) (Destination, error) {
	row := s.db.QueryRowContext(ctx, selectDestByIDSQL, id)
	d, err := scanDest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Destination{}, ErrDestinationNotFound{ID: id}
	}
	if err != nil {
		return Destination{}, fmt.Errorf("get destination %q: %w", id, err)
	}
	return d, nil
}

func (s *sqliteRepository) GetByName(ctx context.Context, name string) (Destination, error) {
	row := s.db.QueryRowContext(ctx, selectDestByNameSQL, name)
	d, err := scanDest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Destination{}, ErrDestinationNotFound{Name: name}
	}
	if err != nil {
		return Destination{}, fmt.Errorf("get destination by name %q: %w", name, err)
	}
	return d, nil
}

func (s *sqliteRepository) List(ctx context.Context, limit int) ([]Destination, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, listDestsSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("list destinations: %w", err)
	}
	defer rows.Close()

	var dests []Destination
	for rows.Next() {
		d, err := scanDest(rows)
		if err != nil {
			return nil, fmt.Errorf("scan destination: %w", err)
		}
		dests = append(dests, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate destinations: %w", err)
	}
	return dests, nil
}

func (s *sqliteRepository) Delete(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, deleteDestSQL, id)
	if err != nil {
		return false, fmt.Errorf("delete destination %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete destination %q rows: %w", id, err)
	}
	if _, err := s.db.ExecContext(ctx, deleteMeasurementSQL, id); err != nil {
		return n > 0, fmt.Errorf("delete measurement of destination %q: %w", id, err)
	}
	return n > 0, nil
}

func (s *sqliteRepository) Measurement(ctx context.Context, id string) (Measurement, bool, error) {
	var m Measurement
	var measuredAt, damageAt string
	err := s.db.QueryRowContext(ctx, selectMeasurementSQL, id).Scan(&m.SizeBytes, &m.BlobCount, &m.FreeBytes, &measuredAt, &m.Damage, &damageAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Measurement{}, false, nil
	}
	if err != nil {
		return Measurement{}, false, fmt.Errorf("measurement of destination %q: %w", id, err)
	}
	m.MeasuredAt, _ = time.Parse(destTimeFormat, measuredAt)
	m.DamageAt, _ = time.Parse(destTimeFormat, damageAt)
	return m, true, nil
}

func (s *sqliteRepository) SaveMeasurement(ctx context.Context, id string, m Measurement) error {
	if _, err := s.db.ExecContext(ctx, saveMeasurementSQL, id, m.SizeBytes, m.BlobCount, m.FreeBytes, formatTime(m.MeasuredAt), m.Damage, formatTime(m.DamageAt)); err != nil {
		return fmt.Errorf("save measurement of destination %q: %w", id, err)
	}
	return nil
}

func (s *sqliteRepository) Maintenance(ctx context.Context, id string) (Maintenance, error) {
	var m Maintenance
	var done, looked string
	err := s.db.QueryRowContext(ctx, selectMaintenanceSQL, id).Scan(&done, &looked, &m.Held)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Maintenance{}, fmt.Errorf("maintenance of destination %q: %w", id, err)
	}
	m.DoneAt, _ = time.Parse(destTimeFormat, done)
	m.LookedAt, _ = time.Parse(destTimeFormat, looked)
	return m, nil
}

func (s *sqliteRepository) SaveMaintenance(ctx context.Context, id string, m Maintenance) error {
	if _, err := s.db.ExecContext(ctx, saveMaintenanceSQL, id, formatTime(m.DoneAt), formatTime(m.LookedAt), m.Held); err != nil {
		return fmt.Errorf("save maintenance of destination %q: %w", id, err)
	}
	return nil
}

func (s *sqliteRepository) Opening(ctx context.Context, id string) (time.Duration, error) {
	var ms int64
	if err := s.db.QueryRowContext(ctx, selectOpeningSQL, id).Scan(&ms); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("opening time of destination %q: %w", id, err)
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func (s *sqliteRepository) SaveOpening(ctx context.Context, id string, took time.Duration) error {
	if _, err := s.db.ExecContext(ctx, saveOpeningSQL, id, took.Milliseconds()); err != nil {
		return fmt.Errorf("save opening time of destination %q: %w", id, err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDest(sc rowScanner) (Destination, error) {
	var (
		d                                                           Destination
		backendRaw                                                  string
		policyRaw                                                   string
		devicePath, deviceMountpoint, deviceLabel, deviceFilesystem string
		deviceTotalBytes                                            int64
		deviceModel, deviceSerial, deviceUUID, deviceObservedAt     string
		createdRaw                                                  string
		updatedRaw                                                  string
	)
	if err := sc.Scan(
		&d.ID, &d.Name, &backendRaw, &d.Location, &d.RelativePath, &d.RepositoryLocation, &d.CapBytes, &policyRaw,
		&d.EncryptionAlgorithm, &d.ProvisioningState, &d.SecretRef,
		&devicePath, &deviceMountpoint, &deviceLabel, &deviceFilesystem, &deviceTotalBytes, &deviceModel, &deviceSerial, &deviceUUID, &deviceObservedAt,
		&createdRaw, &updatedRaw,
	); err != nil {
		return Destination{}, err
	}
	d.BackendKind = BackendKind(backendRaw)
	d.CapPolicy = CapPolicy(policyRaw)
	created, err := time.Parse(destTimeFormat, createdRaw)
	if err != nil {
		return Destination{}, fmt.Errorf("parse created_at %q: %w", createdRaw, err)
	}
	updated, err := time.Parse(destTimeFormat, updatedRaw)
	if err != nil {
		return Destination{}, fmt.Errorf("parse updated_at %q: %w", updatedRaw, err)
	}
	d.CreatedAt = created
	d.UpdatedAt = updated
	if devicePath != "" || deviceUUID != "" || deviceSerial != "" {
		d.DeviceIdentity = &destinationreadiness.DeviceIdentity{DevicePath: devicePath, Mountpoint: deviceMountpoint, Label: deviceLabel, Filesystem: deviceFilesystem, TotalBytes: deviceTotalBytes, Model: deviceModel, Serial: deviceSerial, UUID: deviceUUID}
		if deviceObservedAt != "" {
			if observed, parseErr := time.Parse(destTimeFormat, deviceObservedAt); parseErr == nil {
				d.DeviceIdentityObservedAt = observed
			}
		}
	}
	return d, nil
}

func identityPath(i *destinationreadiness.DeviceIdentity) string {
	if i == nil {
		return ""
	}
	return i.DevicePath
}

func identityMountpoint(i *destinationreadiness.DeviceIdentity) string {
	if i == nil {
		return ""
	}
	return i.Mountpoint
}

func identityLabel(i *destinationreadiness.DeviceIdentity) string {
	if i == nil {
		return ""
	}
	return i.Label
}

func identityFilesystem(i *destinationreadiness.DeviceIdentity) string {
	if i == nil {
		return ""
	}
	return i.Filesystem
}

func identityTotalBytes(i *destinationreadiness.DeviceIdentity) int64 {
	if i == nil {
		return 0
	}
	return i.TotalBytes
}

func identityModel(i *destinationreadiness.DeviceIdentity) string {
	if i == nil {
		return ""
	}
	return i.Model
}

func identitySerial(i *destinationreadiness.DeviceIdentity) string {
	if i == nil {
		return ""
	}
	return i.Serial
}

func identityUUID(i *destinationreadiness.DeviceIdentity) string {
	if i == nil {
		return ""
	}
	return i.UUID
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(destTimeFormat)
}
