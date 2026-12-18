package workspaces

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"

	"react-component-library/internal/imageheader"
)

// MaxAssetBytes bounds one decoded upload. The parser and the MIME allowlist
// live in internal/imageheader so this store and any importer share one answer.
const MaxAssetBytes = imageheader.MaxBytes

// Asset fidelities describe how faithful an upload is to the rendered page.
const (
	AssetFidelityReference = "reference"
	AssetFidelityCaptured  = "captured"
)

const (
	AssetRightsSchemaVersion = "rcl.workspace-asset-rights/v1"

	AssetUseWorkspacePreview = "workspace_preview"
	AssetUseScenarioSource   = "scenario_source"
	AssetUseScenarioRuntime  = "scenario_runtime"
	AssetUseBenchmark        = "benchmark_reference"
)

var allowedAssetUses = map[string]struct{}{
	AssetUseWorkspacePreview: {},
	AssetUseScenarioSource:   {},
	AssetUseScenarioRuntime:  {},
	AssetUseBenchmark:        {},
}

// Asset is one uploaded reference image's metadata. Bytes are served by the
// byte route; this shape is the JSON list/create payload.
type Asset struct {
	ID             string                            `json:"id"`
	WorkspaceID    string                            `json:"workspaceId"`
	Name           string                            `json:"name"`
	Mime           string                            `json:"mime"`
	Bytes          int64                             `json:"bytes"`
	Width          int                               `json:"width"`
	Height         int                               `json:"height"`
	Fidelity       string                            `json:"fidelity"`
	AddedAt        string                            `json:"addedAt"`
	URL            string                            `json:"url"`
	SHA256         string                            `json:"sha256"`
	Rights         *workspacev1.WorkspaceAssetRights `json:"rights"`
	RightsRevision int32                             `json:"rightsRevision"`
}

// AssetInput is a decoded upload. The handler decodes base64; this package
// validates the name, MIME type, size and fidelity, and reads the dimensions.
type AssetInput struct {
	WorkspaceID string
	Name        string
	Mime        string
	Data        []byte
	Fidelity    string
}

// AssetURL is the browser path for one asset's bytes. The handler prefixes the
// API origin; the client builds an absolute URL from this value.
func AssetURL(workspaceID, assetID string) string {
	return "/api/workspaces/" + url.PathEscape(workspaceID) + "/assets/" + url.PathEscape(assetID)
}

func normalizeAssetInput(input AssetInput) (AssetInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return AssetInput{}, invalidAsset("name", "asset name is required")
	}
	input.Mime = imageheader.NormalizeMime(input.Mime)
	if _, ok := imageheader.AllowedMimes[input.Mime]; !ok {
		return AssetInput{}, invalidAsset("mime", "asset mime must be image/png, image/jpeg, image/webp, image/gif or image/svg+xml")
	}
	if len(input.Data) == 0 {
		return AssetInput{}, invalidAsset("data", "asset data is required")
	}
	if len(input.Data) > MaxAssetBytes {
		return AssetInput{}, invalidAsset("data", "asset exceeds the 8 MiB limit")
	}
	input.Fidelity = strings.ToLower(strings.TrimSpace(input.Fidelity))
	if input.Fidelity == "" {
		input.Fidelity = AssetFidelityReference
	}
	if input.Fidelity != AssetFidelityReference && input.Fidelity != AssetFidelityCaptured {
		return AssetInput{}, invalidAsset("fidelity", "asset fidelity must be reference or captured")
	}
	return input, nil
}

func normalizeAssetRights(rights *workspacev1.WorkspaceAssetRights, actor, at string) (*workspacev1.WorkspaceAssetRights, string, error) {
	if rights == nil {
		return nil, "", invalidAsset("rights", "an explicit per-material rights status is required")
	}
	clean := protoCloneAssetRights(rights)
	clean.SchemaVersion = AssetRightsSchemaVersion
	clean.SourceLocator = strings.TrimSpace(clean.GetSourceLocator())
	clean.SourceRevision = strings.TrimSpace(clean.GetSourceRevision())
	clean.LicenseId = strings.TrimSpace(clean.GetLicenseId())
	clean.LicenseUrl = strings.TrimSpace(clean.GetLicenseUrl())
	clean.Attribution = strings.TrimSpace(clean.GetAttribution())
	clean.RecordedBy = strings.TrimSpace(actor)
	clean.RecordedAt = at

	uses := make([]string, 0, len(clean.GetAllowedUses()))
	seen := make(map[string]struct{}, len(clean.GetAllowedUses()))
	for _, use := range clean.GetAllowedUses() {
		use = strings.ToLower(strings.TrimSpace(use))
		if use == "" {
			continue
		}
		if _, ok := allowedAssetUses[use]; !ok {
			return nil, "", invalidAsset("rights.allowed_uses", fmt.Sprintf("unsupported use %q", use))
		}
		if _, ok := seen[use]; ok {
			continue
		}
		seen[use] = struct{}{}
		uses = append(uses, use)
	}
	clean.AllowedUses = uses

	switch clean.GetStatus() {
	case workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_REFERENCE_ONLY:
		for _, use := range uses {
			if use == AssetUseScenarioSource || use == AssetUseScenarioRuntime {
				return nil, "", invalidAsset("rights.allowed_uses", "reference-only assets cannot be shipped in scenario source or runtime")
			}
		}
	case workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_PROHIBITED:
		if len(uses) != 0 {
			return nil, "", invalidAsset("rights.allowed_uses", "prohibited assets cannot declare any allowed use")
		}
	case workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO:
		if clean.GetSourceLocator() == "" {
			return nil, "", invalidAsset("rights.source_locator", "source or original-work declaration is required")
		}
		if clean.GetLicenseId() == "" && clean.GetAttribution() == "" {
			return nil, "", invalidAsset("rights", "a license or attribution is required for scenario use")
		}
		if len(uses) == 0 {
			return nil, "", invalidAsset("rights.allowed_uses", "declare at least one allowed scenario use")
		}
	default:
		return nil, "", invalidAsset("rights.status", "choose reference-only, cleared-for-scenario, or prohibited")
	}

	raw, err := protojson.Marshal(clean)
	if err != nil {
		return nil, "", fmt.Errorf("encode asset rights: %w", err)
	}
	return clean, string(raw), nil
}

func protoCloneAssetRights(rights *workspacev1.WorkspaceAssetRights) *workspacev1.WorkspaceAssetRights {
	if rights == nil {
		return nil
	}
	return &workspacev1.WorkspaceAssetRights{
		Status: rights.GetStatus(), SourceLocator: rights.GetSourceLocator(), SourceRevision: rights.GetSourceRevision(),
		LicenseId: rights.GetLicenseId(), LicenseUrl: rights.GetLicenseUrl(), Attribution: rights.GetAttribution(),
		AllowedUses: append([]string(nil), rights.GetAllowedUses()...), RecordedBy: rights.GetRecordedBy(), RecordedAt: rights.GetRecordedAt(),
		SchemaVersion: rights.GetSchemaVersion(),
	}
}

func decodeAssetRights(raw, storedStatus string) (*workspacev1.WorkspaceAssetRights, error) {
	rights := &workspacev1.WorkspaceAssetRights{}
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" {
		if storedStatus != "" && storedStatus != "unspecified" {
			return nil, fmt.Errorf("asset rights status %q has no rights record", storedStatus)
		}
		return rights, nil
	}
	if err := protojson.Unmarshal([]byte(raw), rights); err != nil {
		return nil, fmt.Errorf("decode asset rights record: %w", err)
	}
	if rights.GetSchemaVersion() != AssetRightsSchemaVersion {
		return nil, fmt.Errorf("unsupported asset rights schema version %q", rights.GetSchemaVersion())
	}
	if assetRightsStatusName(rights.GetStatus()) != storedStatus {
		return nil, fmt.Errorf("asset rights status mismatch: column=%q record=%q", storedStatus, assetRightsStatusName(rights.GetStatus()))
	}
	return rights, nil
}

// invalidAsset produces the same *InvalidError the aggregate validator does,
// so the handler maps every invalid upload and every invalid composition to one
// 400 envelope.
func invalidAsset(path, message string) error {
	return &InvalidError{Issues: []*workspacev1.ValidationIssue{{Path: path, Message: message}}}
}

// ListWorkspaceAssets returns a workspace's uploads newest first.
func (r *SQLiteRepository) ListWorkspaceAssets(ctx context.Context, workspaceID string) ([]Asset, error) {
	if err := r.requireWorkspace(ctx, r.db, workspaceID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+assetColumns+`
		FROM workspace_assets WHERE workspace_id = ?
		ORDER BY created_at DESC, rowid DESC`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list workspace assets: %w", err)
	}
	defer rows.Close()
	assets := make([]Asset, 0)
	for rows.Next() {
		asset, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		assets = append(assets, asset)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate workspace assets: %w", err)
	}
	return assets, nil
}

// ListAllWorkspaceAssets returns upload metadata across every workspace so a
// person can reuse a reference they already uploaded elsewhere. Bytes are not
// part of this read; the byte route stays scoped to the owning workspace.
func (r *SQLiteRepository) ListAllWorkspaceAssets(ctx context.Context) ([]Asset, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+assetColumns+`
		FROM workspace_assets ORDER BY created_at DESC, rowid DESC LIMIT 500`)
	if err != nil {
		return nil, fmt.Errorf("list all workspace assets: %w", err)
	}
	defer rows.Close()
	assets := make([]Asset, 0)
	for rows.Next() {
		asset, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		assets = append(assets, asset)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate all workspace assets: %w", err)
	}
	return assets, nil
}

// GetWorkspaceAsset returns one upload's metadata and bytes, scoped to its
// workspace so an id from another workspace is a miss, never a cross-read.
func (r *SQLiteRepository) GetWorkspaceAsset(ctx context.Context, workspaceID, assetID string) (Asset, []byte, error) {
	var (
		asset Asset
		data  []byte
	)
	var rightsStatus, rightsJSON string
	err := r.db.QueryRowContext(ctx, `SELECT `+assetColumns+`, data
		FROM workspace_assets WHERE id = ? AND workspace_id = ?`, assetID, workspaceID).
		Scan(&asset.ID, &asset.WorkspaceID, &asset.Name, &asset.Mime, &asset.Bytes,
			&asset.Width, &asset.Height, &asset.Fidelity, &asset.AddedAt, &asset.SHA256, &rightsStatus, &rightsJSON, &asset.RightsRevision, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, nil, ErrNotFound
	}
	if err != nil {
		return Asset{}, nil, fmt.Errorf("get workspace asset %q: %w", assetID, err)
	}
	asset.Rights, err = decodeAssetRights(rightsJSON, rightsStatus)
	if err != nil {
		return Asset{}, nil, fmt.Errorf("get workspace asset %q rights: %w", assetID, err)
	}
	asset.URL = AssetURL(asset.WorkspaceID, asset.ID)
	return asset, data, nil
}

// CreateWorkspaceAsset validates and stores one upload. The existence check and
// the insert share a transaction so a workspace deleted concurrently cannot
// leave an orphan row behind a foreign-key error.
func (r *SQLiteRepository) CreateWorkspaceAsset(ctx context.Context, input AssetInput) (Asset, error) {
	clean, err := normalizeAssetInput(input)
	if err != nil {
		return Asset{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Asset{}, fmt.Errorf("begin workspace asset upload: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	asset, err := r.insertWorkspaceAssetInTx(ctx, tx, clean)
	if err != nil {
		return Asset{}, err
	}
	if err := tx.Commit(); err != nil {
		return Asset{}, fmt.Errorf("create workspace asset commit: %w", err)
	}
	return asset, nil
}

func (r *SQLiteRepository) insertWorkspaceAssetInTx(ctx context.Context, tx *sql.Tx, clean AssetInput) (Asset, error) {
	if err := r.requireWritableWorkspace(ctx, tx, clean.WorkspaceID); err != nil {
		return Asset{}, err
	}
	width, height := imageheader.Dimensions(clean.Mime, clean.Data)
	asset := Asset{
		ID:          uuid.NewString(),
		WorkspaceID: clean.WorkspaceID,
		Name:        clean.Name,
		Mime:        clean.Mime,
		Bytes:       int64(len(clean.Data)),
		Width:       width,
		Height:      height,
		Fidelity:    clean.Fidelity,
		AddedAt:     r.timestamp(),
		SHA256:      hashAssetBytes(clean.Data),
		Rights:      &workspacev1.WorkspaceAssetRights{Status: workspacev1.WorkspaceAssetRightsStatus_WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED},
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_assets
		(id, workspace_id, name, mime, bytes, width, height, fidelity, sha256, rights_status, rights_json, rights_revision, data, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'unspecified', '{}', 0, ?, ?)`,
		asset.ID, asset.WorkspaceID, asset.Name, asset.Mime, asset.Bytes,
		asset.Width, asset.Height, asset.Fidelity, asset.SHA256, clean.Data, asset.AddedAt); err != nil {
		return Asset{}, fmt.Errorf("create workspace asset: %w", err)
	}
	asset.URL = AssetURL(asset.WorkspaceID, asset.ID)
	return asset, nil
}

// SetWorkspaceAssetRights records an immutable, optimistic-concurrency-checked
// rights revision bound to the uploaded bytes' SHA-256 digest.
func (r *SQLiteRepository) SetWorkspaceAssetRights(ctx context.Context, workspaceID, assetID string, baseRevision int32, actor string, rights *workspacev1.WorkspaceAssetRights) (Asset, error) {
	if baseRevision < 0 {
		return Asset{}, invalidAsset("base_revision", "must be zero or greater")
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return Asset{}, invalidAsset("actor", "a rights recorder is required")
	}
	cleanRights, rightsJSON, err := normalizeAssetRights(rights, actor, r.timestamp())
	if err != nil {
		return Asset{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Asset{}, fmt.Errorf("begin asset rights update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.requireWritableWorkspace(ctx, tx, workspaceID); err != nil {
		return Asset{}, err
	}

	var currentRevision int32
	var hash string
	var data []byte
	err = tx.QueryRowContext(ctx, `SELECT rights_revision, sha256, data FROM workspace_assets WHERE id = ? AND workspace_id = ?`, assetID, workspaceID).Scan(&currentRevision, &hash, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, fmt.Errorf("read asset rights base: %w", err)
	}
	if currentRevision != baseRevision {
		return Asset{}, ErrAssetRightsConflict
	}
	actualHash := hashAssetBytes(data)
	if hash != "" && !strings.EqualFold(hash, actualHash) {
		return Asset{}, fmt.Errorf("asset %q content digest mismatch", assetID)
	}
	hash = actualHash
	nextRevision := currentRevision + 1
	result, err := tx.ExecContext(ctx, `UPDATE workspace_assets
		SET sha256 = ?, rights_status = ?, rights_json = ?, rights_revision = ?
		WHERE id = ? AND workspace_id = ? AND rights_revision = ?`,
		hash, assetRightsStatusName(cleanRights.GetStatus()), rightsJSON, nextRevision,
		assetID, workspaceID, currentRevision)
	if err != nil {
		return Asset{}, fmt.Errorf("update asset rights: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return Asset{}, fmt.Errorf("inspect asset rights update: %w", err)
	}
	if rowsAffected != 1 {
		return Asset{}, ErrAssetRightsConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_asset_rights_revisions
		(asset_id, revision, sha256, rights_json, recorded_by, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?)`, assetID, nextRevision, hash, rightsJSON, cleanRights.GetRecordedBy(), cleanRights.GetRecordedAt()); err != nil {
		return Asset{}, fmt.Errorf("record asset rights revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Asset{}, fmt.Errorf("commit asset rights update: %w", err)
	}
	asset, _, err := r.GetWorkspaceAsset(ctx, workspaceID, assetID)
	return asset, err
}

func assetRightsStatusName(status workspacev1.WorkspaceAssetRightsStatus) string {
	return strings.ToLower(strings.TrimPrefix(status.String(), "WORKSPACE_ASSET_RIGHTS_STATUS_"))
}

func hashAssetBytes(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// DeleteWorkspaceAsset removes one upload. It is scoped to the workspace and
// idempotent for an existing workspace: a re-sent delete is not an error, but a
// missing workspace is a 404 rather than a silent no-op.
func (r *SQLiteRepository) DeleteWorkspaceAsset(ctx context.Context, workspaceID, assetID string) error {
	if err := r.requireWritableWorkspace(ctx, r.db, workspaceID); err != nil {
		return err
	}
	var referenced int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM workspace_state_source_baselines WHERE workspace_id=? AND asset_id=? LIMIT 1`, workspaceID, assetID).Scan(&referenced); err == nil {
		return ErrSourceBaselineAsset
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check source baseline asset reference: %w", err)
	}
	if _, err := r.db.ExecContext(ctx,
		`DELETE FROM workspace_assets WHERE id = ? AND workspace_id = ?`,
		assetID, workspaceID); err != nil {
		return fmt.Errorf("delete workspace asset: %w", err)
	}
	return nil
}

// requireWritableWorkspace also refuses a curated template: its assets are part
// of the reviewed snapshot, so an upload or delete would let the shelf drift.
func (r *SQLiteRepository) requireWritableWorkspace(ctx context.Context, q queryer, id string) error {
	var provenance string
	if strings.TrimSpace(id) == "" {
		return ErrNotFound
	}
	err := q.QueryRowContext(ctx, `SELECT provenance FROM workspaces WHERE id = ?`, id).Scan(&provenance)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("inspect workspace %q: %w", id, err)
	}
	if provenance == provenanceCurated {
		return ErrCurated
	}
	return nil
}

func (r *SQLiteRepository) requireWorkspace(ctx context.Context, q queryer, id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrNotFound
	}
	var exists int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM workspaces WHERE id = ?`, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("inspect workspace %q: %w", id, err)
	}
	return nil
}

const assetColumns = `id, workspace_id, name, mime, bytes, width, height, fidelity, created_at, sha256, rights_status, rights_json, rights_revision`

type assetScanner interface {
	Scan(dest ...any) error
}

func scanAsset(row assetScanner) (Asset, error) {
	var asset Asset
	var rightsStatus, rightsJSON string
	if err := row.Scan(&asset.ID, &asset.WorkspaceID, &asset.Name, &asset.Mime, &asset.Bytes,
		&asset.Width, &asset.Height, &asset.Fidelity, &asset.AddedAt, &asset.SHA256, &rightsStatus, &rightsJSON, &asset.RightsRevision); err != nil {
		return Asset{}, fmt.Errorf("scan workspace asset: %w", err)
	}
	var err error
	asset.Rights, err = decodeAssetRights(rightsJSON, rightsStatus)
	if err != nil {
		return Asset{}, fmt.Errorf("decode workspace asset rights: %w", err)
	}
	asset.URL = AssetURL(asset.WorkspaceID, asset.ID)
	return asset, nil
}
