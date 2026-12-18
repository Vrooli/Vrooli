// Package aidoor owns LPBS's public AI identity and reservation boundary.
package aidoor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

type Key struct {
	ID       string `json:"id"`
	Token    string `json:"key,omitempty"`
	ParentID string `json:"-"`
	Kind     string `json:"kind"`
	Account  string `json:"business_account_id"`
	Actor    string `json:"-"`
	App      string `json:"app_bundle_key"`
	// Audience is derived from the persisted application scope. It is never
	// accepted from an API request, so callers cannot redirect a credit key.
	Audience   string `json:"audience"`
	Harness    string `json:"harness"`
	Model      string `json:"model"`
	MaxCredits int64  `json:"max_credits"`
	ExpiresAt  int64  `json:"expires_at"`
}

// keyDatabase is the request-scoped SQL surface KeyStore needs. Accepting the
// routed substrate here lets owner methods follow the request's rehearsal
// lease while keeping tests free to use a direct in-memory *sql.DB.
type keyDatabase interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type KeyStore struct{ DB keyDatabase }

// AccountingReceipt returns the caller-safe accounting state for an operation.
// The store owns the reservation join so transport code does not depend on its
// persistence schema.
func (s KeyStore) AccountingReceipt(ctx context.Context, operation string, key Key) (string, *int64, error) {
	var actual, charged sql.NullInt64
	var status sql.NullString
	// Bind the operation twice so each engine infers the native reservation ID
	// type without casting its indexed column (Postgres UUID, SQLite text).
	err := s.DB.QueryRowContext(ctx, `SELECT c.actual_credits,r.status,r.charged_amount
 FROM ai_key_charges c
 LEFT JOIN business_account_credit_reservations r ON r.id=$3 AND r.business_account_id=$4 AND r.actor_identity=$5
 WHERE c.operation_id=$1 AND c.key_id=$2`, operation, key.ID, operation, key.Account, key.Actor).Scan(&actual, &status, &charged)
	if errors.Is(err, sql.ErrNoRows) {
		return "unknown", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if !status.Valid && !(actual.Valid && actual.Int64 == 0) {
		// A cap claim alone cannot authorize recovery of a hold belonging to a
		// different account/actor, even if persisted data is inconsistent.
		return "unknown", nil, nil
	}
	if (status.String == "finalized" || status.String == "overrun") && charged.Valid {
		return "settled", &charged.Int64, nil
	}
	if status.String == "released" || (!status.Valid && actual.Valid && actual.Int64 == 0) {
		zero := int64(0)
		return "released", &zero, nil
	}
	return "pending", nil, nil
}

func (s KeyStore) chargedReservationAmount(ctx context.Context, operation, account string) (int64, error) {
	var charged int64
	err := s.DB.QueryRowContext(ctx, `SELECT charged_amount FROM business_account_credit_reservations WHERE id=$1 AND business_account_id=$2`, operation, account).Scan(&charged)
	return charged, err
}

func (s KeyStore) beginGatewayRun(ctx context.Context, operation string, key Key, featureID, role, digest string) error {
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO ai_gateway_run_operations(operation_id,key_id,feature_id,role,request_digest) VALUES($1,$2,$3,$4,$5) ON CONFLICT(operation_id) DO NOTHING`, operation, key.ID, featureID, role, digest); err != nil {
		return err
	}
	var oldKey, oldFeature, oldRole, oldDigest string
	if err := s.DB.QueryRowContext(ctx, `SELECT key_id,feature_id,role,request_digest FROM ai_gateway_run_operations WHERE operation_id=$1`, operation).Scan(&oldKey, &oldFeature, &oldRole, &oldDigest); err != nil {
		return err
	}
	if oldKey != key.ID || oldFeature != featureID || oldRole != role || oldDigest != digest {
		return errors.New("Gateway run operation conflicts with prior scope")
	}
	return nil
}

func (s KeyStore) IsGatewayRun(ctx context.Context, operation string, key Key) (bool, error) {
	var found int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM ai_gateway_run_operations WHERE operation_id=$1 AND key_id=$2`, operation, key.ID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func randomID() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func hashKey(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func appAudience(app string) (string, error) {
	app = strings.ToLower(strings.TrimSpace(app))
	if app == "" || strings.ContainsAny(app, " /\\\t\r\n") {
		return "", errors.New("canonical app scope is required")
	}
	return consumeridentity.CreditGatewayAudience, nil
}

func validCreditKeyScope(key Key) bool {
	audience, err := appAudience(key.App)
	return err == nil && audience == key.Audience
}

// IssueDevice is called only after consumer authentication. Membership is
// rechecked in the authoritative account store; no email wallet fallback exists.
func (s KeyStore) IssueDevice(ctx context.Context, account, actor, app string, maxCredits int64) (Key, error) {
	audience, err := appAudience(app)
	if err != nil {
		return Key{}, err
	}
	if account == "" || actor == "" || maxCredits <= 0 {
		return Key{}, errors.New("account, actor and positive credit cap required")
	}
	var member int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM business_account_members WHERE business_account_id=$1 AND user_id=$2`, account, actor).Scan(&member); err != nil {
		return Key{}, err
	}
	if member != 1 {
		return Key{}, errors.New("account membership required")
	}
	return s.issue(ctx, Key{Kind: "device", Account: account, Actor: actor, App: strings.ToLower(strings.TrimSpace(app)), Audience: audience, MaxCredits: maxCredits, ExpiresAt: time.Now().Add(monetization.CreditDoorReceiptValidity).Unix()})
}
func (s KeyStore) IssueSession(ctx context.Context, parent Key, harness, model string, maxCredits int64, ttl time.Duration) (Key, error) {
	if !validCreditKeyScope(parent) || parent.Kind != "device" || harness == "" || model == "" || maxCredits <= 0 || maxCredits > parent.MaxCredits || ttl <= 0 || ttl > 24*time.Hour {
		return Key{}, errors.New("invalid session scope")
	}
	audience, _ := appAudience(parent.App)
	expires := time.Now().Add(ttl).Unix()
	if expires > parent.ExpiresAt {
		expires = parent.ExpiresAt
	}
	return s.issue(ctx, Key{ParentID: parent.ID, Kind: "session", Account: parent.Account, Actor: parent.Actor, App: parent.App, Audience: audience, Harness: harness, Model: model, MaxCredits: maxCredits, ExpiresAt: expires})
}
func (s KeyStore) issue(ctx context.Context, key Key) (Key, error) {
	key.ID = randomID()
	key.Token = "vrooli_" + randomID()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO ai_access_keys(id,token_hash,parent_id,kind,business_account_id,actor_identity,app_bundle_key,harness,model,max_credits,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, key.ID, hashKey(key.Token), key.ParentID, key.Kind, key.Account, key.Actor, key.App, key.Harness, key.Model, key.MaxCredits, key.ExpiresAt)
	return key, err
}
func (s KeyStore) Authenticate(ctx context.Context, bearer string) (Key, error) {
	var key Key
	token := strings.TrimPrefix(bearer, "Bearer ")
	if token == bearer || token == "" {
		return key, errors.New("issued bearer key required")
	}
	// Grok requires custom endpoint API keys to use an xAI-style prefix. The
	// Grok launcher adds this transport-only namespace to the scoped session
	// key; normalize it before lookup so it cannot widen or mint authority.
	if strings.HasPrefix(token, "xai-vrooli_") {
		token = strings.TrimPrefix(token, "xai-")
	}
	err := s.DB.QueryRowContext(ctx, `SELECT k.id,k.parent_id,k.kind,k.business_account_id,k.actor_identity,k.app_bundle_key,k.harness,k.model,k.max_credits,k.expires_at FROM ai_access_keys k JOIN business_account_members m ON m.business_account_id=k.business_account_id AND m.user_id=k.actor_identity WHERE k.token_hash=$1 AND k.revoked=FALSE AND k.expires_at>$2 AND (k.parent_id='' OR EXISTS(SELECT 1 FROM ai_access_keys p WHERE p.id=k.parent_id AND p.revoked=FALSE AND p.expires_at>$2))`, hashKey(token), time.Now().Unix()).Scan(&key.ID, &key.ParentID, &key.Kind, &key.Account, &key.Actor, &key.App, &key.Harness, &key.Model, &key.MaxCredits, &key.ExpiresAt)
	if err != nil {
		return Key{}, errors.New("key expired, revoked or unknown")
	}
	key.Audience, err = appAudience(key.App)
	if err != nil {
		return Key{}, errors.New("key has invalid app scope")
	}
	return key, nil
}
func (s KeyStore) Revoke(ctx context.Context, caller Key, id string) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE ai_access_keys SET revoked=TRUE WHERE id=$1 AND (id=$2 OR parent_id=$2)`, id, caller.ID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("key not in caller scope")
	}
	return err
}
