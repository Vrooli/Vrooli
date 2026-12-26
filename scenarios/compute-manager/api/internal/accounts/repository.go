package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/provider"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
)

type Repository struct{ DB *sql.DB }

func NewRepository(db *sql.DB) Repository { return Repository{DB: db} }

// record is one row of provider_accounts. A provider never connected has none
// and reads as PERMISSION_NONE.
type record struct {
	Provider   string
	Permission accountsv1.Permission
	KeyState   string
	Problem    string
	KeyAllows  accountsv1.Permission
	Account    string
	Regions    []Region
	CheckedAt  time.Time
}

func (r Repository) account(ctx context.Context, providerID string) (record, error) {
	out := record{Provider: providerID, Permission: accountsv1.Permission_PERMISSION_NONE}
	var regions, checked string
	err := r.DB.QueryRowContext(ctx, `SELECT permission,key_state,problem,key_allows,account,regions_json,checked_at FROM provider_accounts WHERE provider_id=?`, providerID).
		Scan(&out.Permission, &out.KeyState, &out.Problem, &out.KeyAllows, &out.Account, &regions, &checked)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return record{}, fmt.Errorf("read provider account: %w", err)
	}
	if err := json.Unmarshal([]byte(regions), &out.Regions); err != nil {
		return record{}, fmt.Errorf("read regions of %s: %w", providerID, err)
	}
	out.CheckedAt = parse(checked)
	return out, nil
}

// allow stores what the person chose. The rest of the row stays as it was.
func (r Repository) allow(ctx context.Context, providerID string, p accountsv1.Permission, now time.Time) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO provider_accounts(provider_id,permission,changed_at) VALUES(?,?,?)
 ON CONFLICT(provider_id) DO UPDATE SET permission=excluded.permission,changed_at=excluded.changed_at`, providerID, p, stamp(now))
	return err
}

// checked stores what a check found. It never touches the permission, which
// only a person changes.
func (r Repository) checked(ctx context.Context, rec record) error {
	regions, err := json.Marshal(rec.Regions)
	if err != nil {
		return err
	}
	_, err = r.DB.ExecContext(ctx, `UPDATE provider_accounts SET key_state=?,problem=?,key_allows=?,account=?,regions_json=?,checked_at=? WHERE provider_id=?`,
		rec.KeyState, rec.Problem, rec.KeyAllows, rec.Account, string(regions), stamp(rec.CheckedAt), rec.Provider)
	return err
}

// Step is one thing the person was asked to confirm.
type Step struct {
	ProviderID, StepID, AskID string
	EventTime                 time.Time
	State, Answer             string
	UpdatedAt                 time.Time
}

func (r Repository) Step(ctx context.Context, providerID, stepID string) (Step, error) {
	item := Step{ProviderID: providerID, StepID: stepID}
	var asked, updated string
	err := r.DB.QueryRowContext(ctx, `SELECT ask_id,event_time,state,answer,updated_at FROM provider_setup_steps WHERE provider_id=? AND step_id=?`, providerID, stepID).
		Scan(&item.AskID, &asked, &item.State, &item.Answer, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return item, nil
	}
	item.EventTime, item.UpdatedAt = parse(asked), parse(updated)
	return item, err
}

// StartStep asks again only when the last question is closed without a yes.
func (r Repository) StartStep(ctx context.Context, item Step) (Step, error) {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO provider_setup_steps(provider_id,step_id,ask_id,event_time,state,updated_at) VALUES(?,?,?,?,?,?)
 ON CONFLICT(provider_id,step_id) DO UPDATE SET ask_id=excluded.ask_id,event_time=excluded.event_time,state=excluded.state,answer='',detail='',updated_at=excluded.updated_at
 WHERE provider_setup_steps.state NOT IN ('pending','complete')`, item.ProviderID, item.StepID, item.AskID, stamp(item.EventTime), item.State, stamp(item.UpdatedAt))
	if err != nil {
		return Step{}, err
	}
	return r.Step(ctx, item.ProviderID, item.StepID)
}

// ResolveStep records the step's outcome when it is still in state from, so a
// concurrent resolution cannot be overwritten.
func (r Repository) ResolveStep(ctx context.Context, item Step, from string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE provider_setup_steps SET state=?,answer=?,updated_at=? WHERE provider_id=? AND step_id=? AND ask_id=? AND state=?`,
		item.State, item.Answer, stamp(item.UpdatedAt), item.ProviderID, item.StepID, item.AskID, from)
	return err
}

func (r Repository) PutPrice(ctx context.Context, fact provider.PriceFact) error {
	return putPrice(ctx, r.DB, fact)
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func putPrice(ctx context.Context, db execer, fact provider.PriceFact) error {
	_, err := db.ExecContext(ctx, `INSERT INTO provider_setup_prices(provider_id,region,size,offer_id,currency,server_minor,ipv4_minor,tax_basis,source_url,source_version,observed_at,expires_at,provenance_json,provenance_fingerprint) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(provider_id,region,size) DO UPDATE SET offer_id=excluded.offer_id,currency=excluded.currency,server_minor=excluded.server_minor,ipv4_minor=excluded.ipv4_minor,tax_basis=excluded.tax_basis,source_url=excluded.source_url,source_version=excluded.source_version,observed_at=excluded.observed_at,expires_at=excluded.expires_at,provenance_json=excluded.provenance_json,provenance_fingerprint=excluded.provenance_fingerprint`,
		fact.Provider, fact.Region, fact.Size, fact.OfferID, fact.Currency, fact.ServerMinor, fact.IPv4Minor, fact.TaxBasis, fact.SourceURL, fact.SourceVersion, stamp(fact.ObservedAt), stamp(fact.ExpiresAt), fact.ProvenanceJSON, fact.ProvenanceFingerprint)
	return err
}

// Price reads the stored price of one size in one region.
func (r Repository) Price(ctx context.Context, providerID, region, size string) (provider.PriceFact, bool, error) {
	var f provider.PriceFact
	var observed, expires string
	err := r.DB.QueryRowContext(ctx, `SELECT provider_id,region,size,offer_id,currency,server_minor,ipv4_minor,tax_basis,source_url,source_version,observed_at,expires_at,provenance_json,provenance_fingerprint FROM provider_setup_prices WHERE provider_id=? AND region=? AND size=?`, providerID, region, size).
		Scan(&f.Provider, &f.Region, &f.Size, &f.OfferID, &f.Currency, &f.ServerMinor, &f.IPv4Minor, &f.TaxBasis, &f.SourceURL, &f.SourceVersion, &observed, &expires, &f.ProvenanceJSON, &f.ProvenanceFingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return provider.PriceFact{}, false, nil
	}
	f.ObservedAt, f.ExpiresAt = parse(observed), parse(expires)
	return f, err == nil, err
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parse(value string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, value)
	return t
}
