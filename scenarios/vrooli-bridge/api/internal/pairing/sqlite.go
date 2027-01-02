package pairing

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"github.com/google/uuid"
)

// The API Core executor accepts both *sql.DB tests and routed production DBs.
type sqliteRepository struct {
	db          database.SQLExecutor
	clock       schedule.Clock
	migrateOnce sync.Once
	migrateErr  error
}

// NewSQLiteRepository constructs the production Repository.
func NewSQLiteRepository(db database.SQLExecutor, clk schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clk}
}

var _ Repository = (*sqliteRepository)(nil)

// timeFormat sorts lexicographically in time order, matching the registry
// domain and the wire format.
const timeFormat = time.RFC3339Nano

func (s *sqliteRepository) CreateCode(ctx context.Context, c PairingCode) (PairingCode, error) {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = s.clock.Now().UTC()
	}
	// JSON null leaves first-enrollment defaults available. An empty
	// array explicitly preserves a machine with no execution rights.
	scopes, err := json.Marshal(c.Scopes)
	if err != nil {
		return PairingCode{}, fmt.Errorf("encode scopes: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO pairing_codes (id, code_hash, name, scopes, correlation_id, created_at, expires_at, claimed_at, redeemed_at, redeemed_node_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, '', '', '')`,
		c.ID, c.CodeHash, c.Name, string(scopes), c.CorrelationID,
		c.CreatedAt.Format(timeFormat), c.ExpiresAt.UTC().Format(timeFormat),
	)
	if err != nil {
		return PairingCode{}, fmt.Errorf("insert pairing code: %w", err)
	}
	return c, nil
}

func (s *sqliteRepository) GetCodeByHash(ctx context.Context, codeHash string) (PairingCode, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, code_hash, name, scopes, correlation_id, created_at, expires_at, claimed_at, redeemed_at, redeemed_node_id
		 FROM pairing_codes WHERE code_hash = ?`, codeHash)
	c, err := scanCode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return PairingCode{}, ErrCodeNotFound
	}
	if err != nil {
		return PairingCode{}, fmt.Errorf("get pairing code: %w", err)
	}
	return c, nil
}

// Check the immutable deadline before reserving a code. A previously
// committed claim can still be recovered after its invitation expires.
func (s *sqliteRepository) codeClaimTime(ctx context.Context, id string) (string, error) {
	var expires, claimed, redeemed string
	if err := s.db.QueryRowContext(ctx, `SELECT expires_at, claimed_at, redeemed_at FROM pairing_codes WHERE id=?`, id).
		Scan(&expires, &claimed, &redeemed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrCodeNotFound
		}
		return "", err
	}
	if claimed != "" || redeemed != "" {
		return "", ErrCodeUsed
	}
	deadline, err := time.Parse(timeFormat, expires)
	if err != nil {
		return "", fmt.Errorf("parse pairing deadline: %w", err)
	}
	now := s.clock.Now().UTC()
	if !now.Before(deadline) {
		return "", ErrCodeExpired
	}
	return now.Format(timeFormat), nil
}

func (s *sqliteRepository) ClaimCode(ctx context.Context, id string) error {
	now, err := s.codeClaimTime(ctx, id)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE pairing_codes SET claimed_at=? WHERE id=? AND claimed_at='' AND redeemed_at=''`, now, id)
	if err != nil {
		return fmt.Errorf("claim pairing code: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("claim pairing code rows: %w", err)
	}
	if changed == 0 {
		return ErrCodeUsed
	}
	return nil
}

func (s *sqliteRepository) FinalizeClaimedCode(ctx context.Context, id, nodeID string) error {
	now := s.clock.Now().UTC().Format(timeFormat)
	result, err := s.db.ExecContext(ctx, `UPDATE pairing_codes SET redeemed_at=?, redeemed_node_id=? WHERE id=? AND claimed_at<>'' AND redeemed_at=''`, now, nodeID, id)
	if err != nil {
		return fmt.Errorf("finalize pairing code: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("finalize pairing code rows: %w", err)
	}
	if changed == 0 {
		return ErrCodeUsed
	}
	return nil
}

func (s *sqliteRepository) ClaimRequest(ctx context.Context, id string) error {
	if err := s.ensureColumns(ctx); err != nil {
		return err
	}
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT created_at FROM pairing_requests WHERE id=? AND status='pending' AND claimed_at=''`, id).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRequestDecided
	}
	if err != nil {
		return err
	}
	request := PairingRequest{Status: RequestPending}
	if request.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
		return fmt.Errorf("parse pairing request creation time: %w", err)
	}
	now := s.clock.Now().UTC()
	if request.at(now).Status == RequestExpired {
		return ErrRequestExpired
	}
	result, err := s.db.ExecContext(ctx, `UPDATE pairing_requests SET claimed_at=? WHERE id=? AND status='pending' AND claimed_at=''`, now.Format(timeFormat), id)
	if err != nil {
		return fmt.Errorf("claim pairing request: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("claim pairing request rows: %w", err)
	}
	if changed == 0 {
		return ErrRequestDecided
	}
	return nil
}

func (s *sqliteRepository) FinalizeClaimedRequest(ctx context.Context, id, nodeID string) error {
	if err := s.ensureColumns(ctx); err != nil {
		return err
	}
	now := s.clock.Now().UTC().Format(timeFormat)
	result, err := s.db.ExecContext(ctx,
		`UPDATE pairing_requests SET status=?, node_id=?, decided_at=? WHERE id=? AND status='pending' AND claimed_at<>''`,
		string(RequestApproved), nodeID, now, id)
	if err != nil {
		return fmt.Errorf("finalize pairing request: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("finalize pairing request rows: %w", err)
	}
	if changed == 0 {
		return ErrRequestDecided
	}
	return nil
}

func (s *sqliteRepository) PrepareEnrollmentSaga(ctx context.Context, saga EnrollmentSaga) (EnrollmentSaga, error) {
	if err := s.ensureColumns(ctx); err != nil {
		return EnrollmentSaga{}, err
	}
	if saga.CreatedAt.IsZero() {
		saga.CreatedAt = s.clock.Now().UTC()
	}
	if saga.UpdatedAt.IsZero() {
		saga.UpdatedAt = saga.CreatedAt
	}
	if saga.State == "" {
		saga.State = "prepared"
	}
	facts, err := json.Marshal(saga.Facts)
	if err != nil {
		return EnrollmentSaga{}, fmt.Errorf("encode enrollment facts: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO pairing_enrollment_sagas (correlation_id,code_id,request_id,public_key,facts,state,node_id,last_error,created_at,updated_at,completed_at)
        VALUES (?,?,?,?,?,?,?,?, ?,?,?) ON CONFLICT(correlation_id) DO NOTHING`,
		saga.CorrelationID, saga.CodeID, saga.RequestID, saga.PublicKey, string(facts), saga.State, saga.NodeID, saga.LastError,
		saga.CreatedAt.Format(timeFormat), saga.UpdatedAt.Format(timeFormat), formatNullableTime(saga.CompletedAt))
	if err != nil {
		return EnrollmentSaga{}, fmt.Errorf("prepare enrollment saga: %w", err)
	}
	return s.GetEnrollmentSaga(ctx, saga.CorrelationID)
}

func (s *sqliteRepository) GetEnrollmentSaga(ctx context.Context, correlationID string) (EnrollmentSaga, error) {
	if err := s.ensureColumns(ctx); err != nil {
		return EnrollmentSaga{}, err
	}
	row := s.db.QueryRowContext(ctx, `SELECT correlation_id,code_id,request_id,public_key,facts,state,node_id,last_error,created_at,updated_at,completed_at FROM pairing_enrollment_sagas WHERE correlation_id=?`, correlationID)
	return scanEnrollmentSaga(row)
}

func (s *sqliteRepository) UpdateEnrollmentSaga(ctx context.Context, saga EnrollmentSaga) error {
	if err := s.ensureColumns(ctx); err != nil {
		return err
	}
	saga.UpdatedAt = s.clock.Now().UTC()
	result, err := s.db.ExecContext(ctx, `UPDATE pairing_enrollment_sagas SET state=?,node_id=?,last_error=?,updated_at=?,completed_at=? WHERE correlation_id=?`, saga.State, saga.NodeID, saga.LastError, saga.UpdatedAt.Format(timeFormat), formatNullableTime(saga.CompletedAt), saga.CorrelationID)
	if err != nil {
		return fmt.Errorf("update enrollment saga: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return ErrCodeNotFound
	}
	return nil
}

func (s *sqliteRepository) ListIncompleteEnrollmentSagas(ctx context.Context) ([]EnrollmentSaga, error) {
	if err := s.ensureColumns(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT correlation_id,code_id,request_id,public_key,facts,state,node_id,last_error,created_at,updated_at,completed_at FROM pairing_enrollment_sagas WHERE state NOT IN ('completed','cancelled') ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("list incomplete enrollment sagas: %w", err)
	}
	defer rows.Close()
	var out []EnrollmentSaga
	for rows.Next() {
		saga, err := scanEnrollmentSaga(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, saga)
	}
	return out, rows.Err()
}

func (s *sqliteRepository) BurnCode(ctx context.Context, id, nodeID string) error {
	now, err := s.codeClaimTime(ctx, id)
	if err != nil {
		return err
	}
	// The redeemed_at = '' guard makes this the single-use gate: a second
	// concurrent redeem affects zero rows and is rejected.
	res, err := s.db.ExecContext(ctx,
		`UPDATE pairing_codes SET redeemed_at = ?, redeemed_node_id = ? WHERE id = ? AND claimed_at = '' AND redeemed_at = ''`,
		now, nodeID, id)
	if err != nil {
		return fmt.Errorf("burn pairing code: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("burn pairing code rows: %w", err)
	}
	if n == 0 {
		return ErrCodeUsed
	}
	return nil
}

func (s *sqliteRepository) StoreCredential(ctx context.Context, c Credential) error {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = s.clock.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO node_credentials (node_id, public_key, created_at, revoked_at, machine_id)
		 VALUES (?, ?, ?, '', ?)
		 ON CONFLICT(node_id) DO UPDATE SET public_key = excluded.public_key, created_at = excluded.created_at, revoked_at = '',
		   machine_id = CASE WHEN excluded.machine_id = '' THEN node_credentials.machine_id ELSE excluded.machine_id END`,
		c.NodeID, c.PublicKey, c.CreatedAt.Format(timeFormat), c.MachineID)
	if err != nil {
		return fmt.Errorf("store credential: %w", err)
	}
	return nil
}

func (s *sqliteRepository) RecoverCredential(ctx context.Context, c Credential) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO node_credentials (node_id, public_key, created_at, revoked_at, machine_id)
		 VALUES (?, ?, ?, '', ?) ON CONFLICT(node_id) DO NOTHING`,
		c.NodeID, c.PublicKey, c.CreatedAt.UTC().Format(timeFormat), c.MachineID)
	if err != nil {
		return fmt.Errorf("recover credential: %w", err)
	}
	var active bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM node_credentials WHERE node_id = ? AND public_key = ? AND revoked_at = ''
	)`, c.NodeID, c.PublicKey).Scan(&active); err != nil {
		return fmt.Errorf("verify recovered credential: %w", err)
	}
	if !active {
		return errPairingRetryRequired
	}
	return nil
}

func (s *sqliteRepository) StoreEncryptionPublicKey(ctx context.Context, k EncryptionKey) error {
	if k.CreatedAt.IsZero() {
		k.CreatedAt = s.clock.Now().UTC()
	}
	if k.Algorithm == "" {
		k.Algorithm = "x25519"
	}
	if k.Algorithm != "x25519" {
		return fmt.Errorf("unsupported encryption key algorithm %q", k.Algorithm)
	}
	raw, err := base64.StdEncoding.DecodeString(k.PublicKey)
	if err != nil || len(raw) != 32 {
		return fmt.Errorf("x25519 public key must be 32-byte base64")
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO node_encryption_keys (node_id, public_key, algorithm, created_at, revoked_at)
		 VALUES (?, ?, ?, ?, '')
		 ON CONFLICT(node_id) DO UPDATE SET public_key=excluded.public_key, algorithm=excluded.algorithm, created_at=excluded.created_at, revoked_at=''`,
		k.NodeID, k.PublicKey, k.Algorithm, k.CreatedAt.Format(timeFormat))
	if err != nil {
		return fmt.Errorf("store encryption key: %w", err)
	}
	return nil
}

func (s *sqliteRepository) ActiveEncryptionPublicKey(ctx context.Context, nodeID string) ([]byte, bool, error) {
	var publicKey, algorithm, revokedAt string
	err := s.db.QueryRowContext(ctx, `SELECT public_key, algorithm, revoked_at FROM node_encryption_keys WHERE node_id=?`, nodeID).Scan(&publicKey, &algorithm, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("lookup encryption key: %w", err)
	}
	if revokedAt != "" || algorithm != "x25519" {
		return nil, false, nil
	}
	raw, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(raw) != 32 {
		return nil, false, nil
	}
	return raw, true, nil
}

func (s *sqliteRepository) RevokeEncryptionKey(ctx context.Context, nodeID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE node_encryption_keys SET revoked_at=? WHERE node_id=? AND revoked_at=''`, s.clock.Now().UTC().Format(timeFormat), nodeID)
	if err != nil {
		return fmt.Errorf("revoke encryption key: %w", err)
	}
	return nil
}

func (s *sqliteRepository) RevokeCredential(ctx context.Context, nodeID string) error {
	now := s.clock.Now().UTC().Format(timeFormat)
	_, err := s.db.ExecContext(ctx,
		`UPDATE node_credentials SET revoked_at = ? WHERE node_id = ? AND revoked_at = ''`, now, nodeID)
	if err != nil {
		return fmt.Errorf("revoke credential: %w", err)
	}
	return nil
}

func (s *sqliteRepository) ActivePublicKey(ctx context.Context, nodeID string) (ed25519.PublicKey, bool, error) {
	var pubB64, revokedRaw string
	err := s.db.QueryRowContext(ctx,
		`SELECT public_key, revoked_at FROM node_credentials WHERE node_id = ?`, nodeID).
		Scan(&pubB64, &revokedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("lookup credential: %w", err)
	}
	if revokedRaw != "" {
		return nil, false, nil
	}
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		// A malformed stored key cannot authenticate anything; treat as absent.
		return nil, false, nil
	}
	return ed25519.PublicKey(pub), true, nil
}

func (s *sqliteRepository) ActiveNodeByPublicKey(ctx context.Context, publicKey string) (string, bool, error) {
	var nodeID string
	err := s.db.QueryRowContext(ctx,
		`SELECT node_id FROM node_credentials WHERE public_key = ? AND revoked_at = '' ORDER BY created_at DESC LIMIT 1`, publicKey).
		Scan(&nodeID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("lookup node by credential: %w", err)
	}
	return nodeID, true, nil
}

func (s *sqliteRepository) CreateRequest(ctx context.Context, r PairingRequest) (PairingRequest, error) {
	if err := s.ensureColumns(ctx); err != nil {
		return PairingRequest{}, err
	}
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = s.clock.Now().UTC()
	}
	if r.Status == "" {
		r.Status = RequestPending
	}
	if r.Status != RequestPending {
		return PairingRequest{}, ErrInvalid{Field: "status", Reason: "new pairing requests must start pending"}
	}
	caps, err := marshalStrings(r.Capabilities)
	if err != nil {
		return PairingRequest{}, fmt.Errorf("encode capabilities: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO pairing_requests (id, public_key, name, os, arch, machine_arch, binary_arch, endpoint, capabilities, status, node_id, created_at, decided_at, machine_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, '', ?)`,
		r.ID, r.PublicKey, r.Name, r.OS, r.Arch, r.MachineArch, r.BinaryArch, r.Endpoint, caps, string(r.Status),
		r.CreatedAt.Format(timeFormat), r.MachineID)
	if err != nil {
		return PairingRequest{}, fmt.Errorf("insert pairing request: %w", err)
	}
	return r, nil
}

func (s *sqliteRepository) GetRequest(ctx context.Context, id string) (PairingRequest, error) {
	if err := s.ensureColumns(ctx); err != nil {
		return PairingRequest{}, err
	}
	row := s.db.QueryRowContext(ctx,
		`SELECT id, public_key, name, os, arch, machine_arch, binary_arch, endpoint, capabilities, status, node_id, created_at, decided_at, machine_id
		 FROM pairing_requests WHERE id = ?`, id)
	r, err := scanRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return PairingRequest{}, ErrRequestNotFound
	}
	if err != nil {
		return PairingRequest{}, fmt.Errorf("get pairing request: %w", err)
	}
	return r, nil
}

func (s *sqliteRepository) DecideRequest(ctx context.Context, id string, status RequestStatus, nodeID string) error {
	if err := s.ensureColumns(ctx); err != nil {
		return err
	}
	if !RequestPending.CanTransitionTo(status) {
		if !status.Valid() {
			return ErrInvalid{Field: "status", Reason: fmt.Sprintf("unknown target request status %q", status)}
		}
		return ErrRequestDecided
	}
	now := s.clock.Now().UTC().Format(timeFormat)
	res, err := s.db.ExecContext(ctx,
		`UPDATE pairing_requests SET status = ?, node_id = ?, decided_at = ? WHERE id = ? AND status = 'pending' AND claimed_at = ''`,
		string(status), nodeID, now, id)
	if err != nil {
		return fmt.Errorf("decide pairing request: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("decide pairing request rows: %w", err)
	}
	if n == 0 {
		return ErrRequestDecided
	}
	return nil
}

func (s *sqliteRepository) ListRequests(ctx context.Context, includeDecided bool) ([]PairingRequest, error) {
	if err := s.ensureColumns(ctx); err != nil {
		return nil, err
	}
	query := `SELECT id, public_key, name, os, arch, machine_arch, binary_arch, endpoint, capabilities, status, node_id, created_at, decided_at, machine_id
		FROM pairing_requests `
	if !includeDecided {
		query += `WHERE status = 'pending' `
	}
	query += `ORDER BY created_at DESC, id DESC`

	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list pairing requests: %w", err)
	}
	defer rows.Close()

	var out []PairingRequest
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("scan pairing request: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pairing requests: %w", err)
	}
	return out, nil
}

func (s *sqliteRepository) ensureColumns(ctx context.Context) error {
	s.migrateOnce.Do(func() {
		for _, stmt := range []string{
			`ALTER TABLE pairing_requests ADD COLUMN machine_arch TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE pairing_requests ADD COLUMN binary_arch TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE pairing_requests ADD COLUMN claimed_at TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE pairing_requests ADD COLUMN machine_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE pairing_enrollment_sagas ADD COLUMN request_id TEXT NOT NULL DEFAULT ''`,
		} {
			_, s.migrateErr = s.db.ExecContext(ctx, stmt)
			if s.migrateErr != nil && !strings.Contains(s.migrateErr.Error(), "duplicate column") {
				return
			}
			s.migrateErr = nil
		}
	})
	return s.migrateErr
}

// --- scan / encode helpers (local to pairing; mirror the registry domain) ---

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCode(s rowScanner) (PairingCode, error) {
	var (
		c          PairingCode
		scopesRaw  string
		createdRaw string
		expiresRaw string
		redeemRaw  string
	)
	var claimedRaw string
	if err := s.Scan(&c.ID, &c.CodeHash, &c.Name, &scopesRaw, &c.CorrelationID, &createdRaw, &expiresRaw, &claimedRaw, &redeemRaw, &c.RedeemedNodeID); err != nil {
		return PairingCode{}, err
	}
	var err error
	if err = json.Unmarshal([]byte(scopesRaw), &c.Scopes); err != nil {
		return PairingCode{}, fmt.Errorf("decode scopes: %w", err)
	}
	if c.CreatedAt, err = time.Parse(timeFormat, createdRaw); err != nil {
		return PairingCode{}, fmt.Errorf("parse created_at: %w", err)
	}
	if c.ExpiresAt, err = time.Parse(timeFormat, expiresRaw); err != nil {
		return PairingCode{}, fmt.Errorf("parse expires_at: %w", err)
	}
	if c.RedeemedAt, err = parseNullableTime(redeemRaw); err != nil {
		return PairingCode{}, fmt.Errorf("parse redeemed_at: %w", err)
	}
	if c.ClaimedAt, err = parseNullableTime(claimedRaw); err != nil {
		return PairingCode{}, fmt.Errorf("parse claimed_at: %w", err)
	}
	return c, nil
}

func scanEnrollmentSaga(s rowScanner) (EnrollmentSaga, error) {
	var saga EnrollmentSaga
	var facts, created, updated, completed string
	if err := s.Scan(&saga.CorrelationID, &saga.CodeID, &saga.RequestID, &saga.PublicKey, &facts, &saga.State, &saga.NodeID, &saga.LastError, &created, &updated, &completed); err != nil {
		return EnrollmentSaga{}, err
	}
	if err := json.Unmarshal([]byte(facts), &saga.Facts); err != nil {
		return EnrollmentSaga{}, fmt.Errorf("decode enrollment facts: %w", err)
	}
	var err error
	if saga.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
		return EnrollmentSaga{}, err
	}
	if saga.UpdatedAt, err = time.Parse(timeFormat, updated); err != nil {
		return EnrollmentSaga{}, err
	}
	if saga.CompletedAt, err = parseNullableTime(completed); err != nil {
		return EnrollmentSaga{}, err
	}
	return saga, nil
}

func scanRequest(s rowScanner) (PairingRequest, error) {
	var (
		r          PairingRequest
		capsRaw    string
		statusRaw  string
		createdRaw string
		decidedRaw string
	)
	if err := s.Scan(&r.ID, &r.PublicKey, &r.Name, &r.OS, &r.Arch, &r.MachineArch, &r.BinaryArch, &r.Endpoint,
		&capsRaw, &statusRaw, &r.NodeID, &createdRaw, &decidedRaw, &r.MachineID); err != nil {
		return PairingRequest{}, err
	}
	var err error
	if r.Capabilities, err = unmarshalStrings(capsRaw); err != nil {
		return PairingRequest{}, fmt.Errorf("decode capabilities: %w", err)
	}
	r.Status = RequestStatus(statusRaw)
	if !r.Status.Valid() {
		return PairingRequest{}, ErrInvalid{Field: "status", Reason: fmt.Sprintf("unknown persisted request status %q", statusRaw)}
	}
	if r.CreatedAt, err = time.Parse(timeFormat, createdRaw); err != nil {
		return PairingRequest{}, fmt.Errorf("parse created_at: %w", err)
	}
	if r.DecidedAt, err = parseNullableTime(decidedRaw); err != nil {
		return PairingRequest{}, fmt.Errorf("parse decided_at: %w", err)
	}
	return r, nil
}

func marshalStrings(v []string) (string, error) {
	if v == nil {
		v = []string{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalStrings(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func parseNullableTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	return time.Parse(timeFormat, raw)
}

func formatNullableTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeFormat)
}

// ActiveNodesByMachine lists the nodes that stated this machine id, newest
// first.
func (s *sqliteRepository) ActiveNodesByMachine(ctx context.Context, machineID string) ([]Credential, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT node_id, public_key FROM node_credentials WHERE machine_id = ? AND revoked_at = '' ORDER BY created_at DESC`, machineID)
	if err != nil {
		return nil, fmt.Errorf("lookup nodes by machine: %w", err)
	}
	defer rows.Close()
	var out []Credential
	for rows.Next() {
		var c Credential
		if err := rows.Scan(&c.NodeID, &c.PublicKey); err != nil {
			return nil, fmt.Errorf("lookup nodes by machine: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// OlderNodeOnMachine is the node that stated the same machine id before this
// one did. Empty when there is none.
func (s *sqliteRepository) OlderNodeOnMachine(ctx context.Context, nodeID string) (string, error) {
	var older string
	err := s.db.QueryRowContext(ctx,
		`SELECT other.node_id FROM node_credentials me JOIN node_credentials other
		   ON other.machine_id = me.machine_id AND other.node_id <> me.node_id AND other.rowid < me.rowid
		 WHERE me.node_id = ? AND me.machine_id <> '' AND me.revoked_at = '' AND other.revoked_at = ''
		 ORDER BY other.rowid DESC LIMIT 1`, nodeID).Scan(&older)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return older, err
}

// RecordMachine notes which computer a node runs on.
func (s *sqliteRepository) RecordMachine(ctx context.Context, nodeID, machineID string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE node_credentials SET machine_id = ? WHERE node_id = ? AND revoked_at = ''`, machineID, nodeID); err != nil {
		return fmt.Errorf("record node machine: %w", err)
	}
	return nil
}
