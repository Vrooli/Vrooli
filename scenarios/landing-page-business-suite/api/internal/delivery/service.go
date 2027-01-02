package delivery

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"
)

// Store is the narrow SQL boundary used by delivery persistence.
//
// seam: Store
type Store interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Service owns storage configuration, artifact metadata, and provider-backed
// upload and download operations for the delivery domain.
type Service struct {
	db          Store
	resolver    RequestStoreResolver
	providers   map[string]StorageProvider
	credentials CredentialIO
}

func (s *Service) bindRequest(ctx context.Context) (*Service, error) {
	if s.resolver == nil {
		return s, nil
	}
	db, err := s.resolver.ResolveRequestStore(ctx)
	if err != nil {
		return nil, err
	}
	bound := *s
	bound.db = db
	bound.resolver = nil
	return &bound, nil
}

func NewService(db Store, providers ...StorageProvider) *Service {
	return newService(db, nil, providers...)
}

// NewServiceWithRequestStore composes a Service with a request-store resolver.
// The resolver is called once per operation and the returned concrete Store is
// used for every query, write, and provider-settings read in that operation.
func NewServiceWithRequestStore(resolver RequestStoreResolver, providers ...StorageProvider) *Service {
	return newService(nil, resolver, providers...)
}

func newService(db Store, resolver RequestStoreResolver, providers ...StorageProvider) *Service {
	registered := map[string]StorageProvider{}
	for _, provider := range providers {
		if provider == nil {
			continue
		}
		key := strings.TrimSpace(provider.ProviderKey())
		if key == "" {
			continue
		}
		registered[key] = provider
	}

	if _, ok := registered["s3"]; !ok {
		registered["s3"] = S3StorageProvider{}
	}

	return &Service{
		db:        db,
		resolver:  resolver,
		providers: registered,
	}
}

var ErrStorageNotConfigured = errors.New("download storage not configured")

var ErrImmutableArtifactConflict = errors.New("immutable artifact conflict")

// CredentialField* name the credential-authority fields that own download
// bucket secrets. The settings row keeps only non-secret configuration; these
// values are written through to the authority and never persisted beside it.
const (
	CredentialFieldAccessKeyID     = "delivery-s3-access-key-id"
	CredentialFieldSecretAccessKey = "delivery-s3-secret-access-key"
	CredentialFieldSessionToken    = "delivery-s3-session-token"
)

// Download storage defaults keep a fresh deployment usable without hand-typed
// bucket settings. Every value remains visible and editable in the admin portal
// and is only applied when the operator has not supplied their own.
const (
	DefaultRegion              = "us-east-1"
	DefaultSignedURLTTLSeconds = 900
	DefaultObjectPrefix        = "artifacts"
)

// CredentialIO is the authority-backed secret boundary for download storage.
// Read reports a stored value; Write replaces it; Delete clears it. The values
// never touch download_storage_settings.
type CredentialIO struct {
	Read   func(ctx context.Context, field string) (string, error)
	Write  func(ctx context.Context, field, value string) error
	Delete func(ctx context.Context, field string) error
}

// WithCredentialIO installs the authority-backed credential boundary. When it
// is absent, an attempt to store credentials is refused rather than silently
// dropped.
func (s *Service) WithCredentialIO(io CredentialIO) *Service {
	s.credentials = io
	return s
}

// DefaultBucketFor derives a stable, S3-safe bucket name from a bundle key so
// the portal can present a sensible default the operator can override before
// saving.
func DefaultBucketFor(bundleKey string) string {
	slug := strings.ToLower(strings.TrimSpace(bundleKey))
	var builder strings.Builder
	pendingDash := false
	for _, r := range slug {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			if pendingDash && builder.Len() > 0 {
				builder.WriteByte('-')
			}
			pendingDash = false
			builder.WriteRune(r)
		default:
			pendingDash = true
		}
	}
	result := strings.Trim(builder.String(), "-")
	if result == "" {
		result = "vrooli"
	}
	return result + "-downloads"
}

// storageSettingsWithDefaults fills empty non-secret settings with the
// deployment defaults. It is used for operator display and for persisting a
// save, never to mask a missing settings row at runtime.
func storageSettingsWithDefaults(settings StorageSettings, bundleKey string) StorageSettings {
	if strings.TrimSpace(settings.Provider) == "" {
		settings.Provider = "s3"
	}
	if strings.TrimSpace(settings.Bucket) == "" {
		settings.Bucket = DefaultBucketFor(bundleKey)
	}
	if strings.TrimSpace(settings.Region) == "" {
		settings.Region = DefaultRegion
	}
	if strings.TrimSpace(settings.DefaultPrefix) == "" {
		settings.DefaultPrefix = DefaultObjectPrefix
	}
	if settings.SignedURLTTLSeconds <= 0 {
		settings.SignedURLTTLSeconds = DefaultSignedURLTTLSeconds
	}
	return settings
}

func normalizeOptionalString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (s *Service) HasProvider(providerKey string) bool {
	_, ok := s.providers[strings.TrimSpace(providerKey)]
	return ok
}

func (s *Service) GetSettings(ctx context.Context, bundleKey string) (*StorageSettings, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.GetSettings(ctx, bundleKey)
	}
	bundleKey = strings.TrimSpace(bundleKey)
	if bundleKey == "" {
		return nil, fmt.Errorf("bundle_key is required")
	}

	query := `
		SELECT id, bundle_key, provider, bucket, region, endpoint, force_path_style, default_prefix,
		       signed_url_ttl_seconds, public_base_url,
		       created_at, updated_at
		FROM download_storage_settings
		WHERE bundle_key = $1
		LIMIT 1
	`

	row := s.db.QueryRowContext(ctx, query, bundleKey)
	var settings StorageSettings
	var provider, bucket, region, endpoint, defaultPrefix, publicBaseURL sql.NullString
	var ttl sql.NullInt64
	if err := row.Scan(
		&settings.ID,
		&settings.BundleKey,
		&provider,
		&bucket,
		&region,
		&endpoint,
		&settings.ForcePathStyle,
		&defaultPrefix,
		&ttl,
		&publicBaseURL,
		&settings.CreatedAt,
		&settings.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	settings.Provider = strings.TrimSpace(provider.String)
	if settings.Provider == "" {
		settings.Provider = "s3"
	}
	settings.Bucket = strings.TrimSpace(bucket.String)
	settings.Region = strings.TrimSpace(region.String)
	settings.Endpoint = strings.TrimSpace(endpoint.String)
	settings.DefaultPrefix = strings.TrimSpace(defaultPrefix.String)
	settings.PublicBaseURL = strings.TrimSpace(publicBaseURL.String)
	if ttl.Valid && ttl.Int64 > 0 {
		settings.SignedURLTTLSeconds = int(ttl.Int64)
	} else {
		settings.SignedURLTTLSeconds = 900
	}

	return &settings, nil
}

func (s *Service) SettingsSnapshot(ctx context.Context, bundleKey string) (*StorageSettingsSnapshot, error) {
	settings, err := s.GetSettings(ctx, bundleKey)
	if err != nil {
		return nil, err
	}

	presence := s.CredentialPresence(ctx)
	snapshot := &StorageSettingsSnapshot{
		Provider:                 "s3",
		Region:                   DefaultRegion,
		DefaultPrefix:            DefaultObjectPrefix,
		SignedURLTTLSeconds:      DefaultSignedURLTTLSeconds,
		CredentialsFromAuthority: presence.source() == CredentialSourceAuthority,
		AccessKeyIDSet:           presence.AccessKeyIDSet,
		SecretAccessKeySet:       presence.SecretAccessKeySet,
		SessionTokenSet:          presence.SessionTokenSet,
		AccessKeyIDState:         string(presence.AccessKeyID),
		SecretAccessKeyState:     string(presence.SecretAccessKey),
		SessionTokenState:        string(presence.SessionToken),
		CredentialsSource:        presence.CredentialsSource,
		CredentialDetail:         presence.Detail,
		SessionTokenOptional:     true,
		SettingsRowAvailable:     settings != nil,
	}

	if settings != nil {
		resolved := storageSettingsWithDefaults(*settings, bundleKey)
		snapshot.Provider = resolved.Provider
		snapshot.Bucket = resolved.Bucket
		snapshot.Region = resolved.Region
		snapshot.Endpoint = settings.Endpoint
		snapshot.ForcePathStyle = settings.ForcePathStyle
		snapshot.DefaultPrefix = resolved.DefaultPrefix
		snapshot.SignedURLTTLSeconds = resolved.SignedURLTTLSeconds
		snapshot.PublicBaseURL = settings.PublicBaseURL
	} else {
		snapshot.Bucket = DefaultBucketFor(bundleKey)
	}

	return snapshot, nil
}

// credentialPresent reports whether the authority holds a value for field. A
// provider that cannot be reached is treated as absent for display purposes;
// the readiness gate is the surface that proves a value actually works.
func (s *Service) credentialPresent(ctx context.Context, field string) bool {
	if s.credentials.Read == nil {
		return false
	}
	value, err := s.credentials.Read(ctx, field)
	if err != nil {
		return false
	}
	return strings.TrimSpace(value) != ""
}

func (s *Service) ValidateStorageSettings(settings StorageSettings) error {
	providerKey := strings.TrimSpace(settings.Provider)
	if providerKey == "" {
		providerKey = "s3"
	}
	if _, ok := s.providers[providerKey]; !ok {
		return fmt.Errorf("unsupported provider %q", providerKey)
	}

	return ValidateSettings(settings)
}

func (s *Service) SaveSettings(ctx context.Context, bundleKey string, update StorageSettingsUpdate) (*StorageSettingsSnapshot, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.SaveSettings(ctx, bundleKey, update)
	}
	bundleKey = strings.TrimSpace(bundleKey)
	if bundleKey == "" {
		return nil, fmt.Errorf("bundle_key is required")
	}
	// Credential values are authority-owned. Write them through before touching
	// the settings row so a rejected provider write cannot leave a half-save.
	if err := s.applyCredentialUpdates(ctx, update); err != nil {
		return nil, err
	}

	existing, err := s.GetSettings(ctx, bundleKey)
	if err != nil {
		return nil, err
	}

	settings := StorageSettings{
		BundleKey:           bundleKey,
		Provider:            "s3",
		SignedURLTTLSeconds: 900,
	}
	if existing != nil {
		settings = *existing
	}

	settings = ApplySettingsUpdate(settings, update)

	if err := s.ValidateStorageSettings(settings); err != nil {
		return nil, err
	}

	// Persist defaults for any non-secret field the operator left blank so a
	// fresh install works without hand-typed bucket settings. Applied after
	// validation so an explicit zero TTL is still rejected.
	settings = storageSettingsWithDefaults(settings, bundleKey)

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO download_storage_settings (
			bundle_key, provider, bucket, region, endpoint, force_path_style, default_prefix,
			signed_url_ttl_seconds, public_base_url, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9, NOW())
		ON CONFLICT (bundle_key) DO UPDATE SET
			provider = EXCLUDED.provider,
			bucket = EXCLUDED.bucket,
			region = EXCLUDED.region,
			endpoint = EXCLUDED.endpoint,
			force_path_style = EXCLUDED.force_path_style,
			default_prefix = EXCLUDED.default_prefix,
			signed_url_ttl_seconds = EXCLUDED.signed_url_ttl_seconds,
			public_base_url = EXCLUDED.public_base_url,
			updated_at = NOW()
	`, bundleKey, settings.Provider,
		normalizeOptionalString(&settings.Bucket),
		normalizeOptionalString(&settings.Region),
		normalizeOptionalString(&settings.Endpoint),
		settings.ForcePathStyle,
		normalizeOptionalString(&settings.DefaultPrefix),
		settings.SignedURLTTLSeconds,
		normalizeOptionalString(&settings.PublicBaseURL),
	)
	if err != nil {
		return nil, fmt.Errorf("save download storage settings: %w", err)
	}

	return s.SettingsSnapshot(ctx, bundleKey)
}

// applyCredentialUpdates writes operator-supplied bucket credentials through to
// the authority. An empty value clears the stored credential. When no authority
// boundary is installed the update is refused, matching the previous contract.
func (s *Service) applyCredentialUpdates(ctx context.Context, update StorageSettingsUpdate) error {
	fields := []struct {
		name  string
		value *string
	}{
		{CredentialFieldAccessKeyID, update.AccessKeyID},
		{CredentialFieldSecretAccessKey, update.SecretAccessKey},
		{CredentialFieldSessionToken, update.SessionToken},
	}
	for _, field := range fields {
		if field.value == nil {
			continue
		}
		if s.credentials.Write == nil || s.credentials.Delete == nil {
			return fmt.Errorf("download credentials must be provisioned through the credential authority")
		}
		value := strings.TrimSpace(*field.value)
		if value == "" {
			if err := s.credentials.Delete(ctx, field.name); err != nil {
				return fmt.Errorf("clear credential %s: %w", field.name, err)
			}
			continue
		}
		if err := s.credentials.Write(ctx, field.name, value); err != nil {
			return fmt.Errorf("store credential %s: %w", field.name, err)
		}
	}
	return nil
}

func (s *Service) resolveStorage(ctx context.Context, settings StorageSettings) (Storage, error) {
	providerKey := strings.TrimSpace(settings.Provider)
	if providerKey == "" {
		providerKey = "s3"
	}
	provider, ok := s.providers[providerKey]
	if !ok {
		return nil, fmt.Errorf("unsupported provider %q", providerKey)
	}
	return provider.New(ctx, settings)
}

func (s *Service) requireConfiguredSettings(ctx context.Context, bundleKey string) (*StorageSettings, error) {
	settings, err := s.GetSettings(ctx, bundleKey)
	if err != nil {
		return nil, err
	}
	if settings == nil {
		return nil, ErrStorageNotConfigured
	}
	if strings.TrimSpace(settings.Bucket) == "" {
		return nil, ErrStorageNotConfigured
	}
	if settings.SignedURLTTLSeconds <= 0 {
		settings.SignedURLTTLSeconds = DefaultSignedURLTTLSeconds
	}
	return settings, nil
}

func (s *Service) TestConnection(ctx context.Context, bundleKey string) error {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return err
	}
	if bound != s {
		return bound.TestConnection(ctx, bundleKey)
	}
	settings, err := s.requireConfiguredSettings(ctx, bundleKey)
	if err != nil {
		return err
	}
	storage, err := s.resolveStorage(ctx, *settings)
	if err != nil {
		return err
	}
	if verifier, ok := storage.(OperationVerifier); ok {
		return verifier.VerifyOperations(ctx, settings.Bucket, settings.DefaultPrefix)
	}
	return storage.TestConnection(ctx, settings.Bucket)
}

// ValidateStorage runs the two-level delivery validation:
//
//  1. Presence — each required credential field is checked without retrieving
//     its value.
//  2. Operational — only after presence succeeds, the configured bucket is
//     proven writable, readable, and cleanable.
//
// A failure returns Ready=false with a structured Diagnostic and the AWS/Vrooli
// provisioning guide so an operator can act. The returned error mirrors the
// diagnostic for callers that branch on error rather than on the result.
func (s *Service) ValidateStorage(ctx context.Context, bundleKey string) (*StorageValidationResult, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.ValidateStorage(ctx, bundleKey)
	}
	started := time.Now()
	presence := s.CredentialPresence(ctx)
	result := &StorageValidationResult{
		CheckedAt: started.UTC(),
		Presence:  presence,
	}

	settings, settingsErr := s.GetSettings(ctx, bundleKey)
	if settingsErr != nil {
		return finishValidation(result, started, newDiagnosticError(
			CodeOperationFailed,
			fmt.Sprintf("read delivery storage settings: %v", settingsErr),
			"ReadSettings", "", "", "Confirm the delivery database is reachable, then retry.", true,
		))
	}
	if settings == nil || strings.TrimSpace(settings.Bucket) == "" {
		guide := BuildProvisioningGuide(DefaultBucketFor(bundleKey), DefaultRegion)
		diagnostic := newDiagnosticError(
			CodeBucketNameMissing,
			"delivery storage bucket name is not configured",
			"ReadSettings", "", "",
			"Set the bucket and region in the delivery storage settings, or provision the delivery credentials and save the storage wizard.", false,
		)
		result.Bucket = guide.Bucket
		result.Region = guide.Region
		result.Guide = &guide
		return finishValidation(result, started, diagnostic)
	}

	resolved := storageSettingsWithDefaults(*settings, bundleKey)
	result.Bucket = resolved.Bucket
	result.Region = resolved.Region

	if s.credentials.Read == nil {
		// No credential-authority boundary is installed on this host. Presence
		// cannot be assessed, so fall through to the operational proof rather
		// than report a misleading "missing credential". Production always
		// installs the boundary.
	} else if hasAuthorityFault(presence.AccessKeyID, presence.SecretAccessKey, presence.SessionToken) {
		guide := BuildProvisioningGuide(result.Bucket, result.Region)
		result.Guide = &guide
		return finishValidation(result, started, newDiagnosticError(
			CodeAuthorityUnavailable,
			"the credential authority is unavailable, so delivery credential presence cannot be confirmed",
			"ResolveCredentials", result.Bucket, result.Region,
			"Restore this host's credential authority (for example, unlock the keyring) and retest. Do not treat an authority outage as an absent credential.", true,
		))
	} else if !presence.RequiredConfigured() {
		guide := BuildProvisioningGuide(result.Bucket, result.Region)
		result.Guide = &guide
		return finishValidation(result, started, MissingCredentialsDiagnostic(presence, result.Bucket, result.Region))
	}

	storage, err := s.resolveStorage(ctx, resolved)
	if err != nil {
		guide := BuildProvisioningGuide(result.Bucket, result.Region)
		result.Guide = &guide
		return finishValidation(result, started, newDiagnosticError(
			CodeCredentialConfigInvalid,
			fmt.Sprintf("build the delivery storage client: %v", err),
			"BuildClient", result.Bucket, result.Region,
			"Confirm the provider, endpoint, and region settings are valid, then retest.", false,
		))
	}

	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if verifier, ok := storage.(OperationVerifier); ok {
		err = verifier.VerifyOperations(probeCtx, resolved.Bucket, resolved.DefaultPrefix)
	} else {
		err = storage.TestConnection(probeCtx, resolved.Bucket)
	}
	if err != nil {
		if diagnostic, ok := FromDiagnostic(err); ok {
			return finishValidation(result, started, &DiagnosticError{Diagnostic: *diagnostic})
		}
		return finishValidation(result, started, ClassifyS3Error(err, "HeadBucket", resolved.Bucket, resolved.Region))
	}
	result.Ready = true
	return finishValidation(result, started, nil)
}

func finishValidation(result *StorageValidationResult, started time.Time, diagnostic *DiagnosticError) (*StorageValidationResult, error) {
	result.LatencyMS = time.Since(started).Milliseconds()
	if diagnostic != nil {
		result.Ready = false
		result.Diagnostic = &diagnostic.Diagnostic
		return result, diagnostic
	}
	return result, nil
}

func (s *Service) PresignUpload(ctx context.Context, bundleKey string, req PresignUploadRequest) (*PresignUploadResponse, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.PresignUpload(ctx, bundleKey, req)
	}
	settings, err := s.requireConfiguredSettings(ctx, bundleKey)
	if err != nil {
		return nil, err
	}
	storage, err := s.resolveStorage(ctx, *settings)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(req.Filename) == "" {
		return nil, fmt.Errorf("filename is required")
	}
	if strings.TrimSpace(req.Platform) != "" {
		osPlatform, _, err := NormalizeCatalogPlatform(req.Platform)
		if err != nil {
			return nil, err
		}
		req.Platform = osPlatform
	}

	objectKey, err := BuildObjectKey(*settings, bundleKey, req)
	if err != nil {
		return nil, err
	}

	ttl := 10 * time.Minute
	uploadURL, requiredHeaders, err := storage.PresignPut(ctx, settings.Bucket, objectKey, ttl, req.ContentType)
	if err != nil {
		return nil, err
	}
	uploadURL, err = validatePresignedURL(uploadURL)
	if err != nil {
		return nil, err
	}

	return &PresignUploadResponse{
		UploadURL:       uploadURL,
		RequiredHeaders: requiredHeaders,
		Bucket:          settings.Bucket,
		ObjectKey:       objectKey,
		ExpiresAt:       time.Now().UTC().Add(ttl),
		StableObjectURI: StableS3URI(settings.Bucket, objectKey),
	}, nil
}

func (s *Service) CommitArtifact(ctx context.Context, bundleKey string, req CommitArtifactRequest) (*Artifact, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.CommitArtifact(ctx, bundleKey, req)
	}
	settings, err := s.requireConfiguredSettings(ctx, bundleKey)
	if err != nil {
		return nil, err
	}
	storage, err := s.resolveStorage(ctx, *settings)
	if err != nil {
		return nil, err
	}

	bucket := strings.TrimSpace(req.Bucket)
	if bucket == "" {
		bucket = settings.Bucket
	}
	if strings.TrimSpace(bucket) == "" || strings.TrimSpace(req.ObjectKey) == "" {
		return nil, fmt.Errorf("bucket and object_key are required")
	}
	if strings.TrimSpace(req.ReleaseID) != "" && strings.TrimSpace(req.SHA512) == "" {
		return nil, fmt.Errorf("sha512 is required for release-bound artifact commits")
	}
	if targetID := strings.TrimSpace(req.Platform); targetID != "" {
		osPlatform, architecture, err := NormalizeCatalogPlatform(targetID)
		if err != nil {
			return nil, err
		}
		req.Platform = osPlatform
		req.Metadata = catalogArtifactMetadata(req.Metadata, targetID, osPlatform, architecture)
	}

	if req.ReleaseID != "" {
		if req.Metadata == nil {
			req.Metadata = map[string]any{}
		}
		// Free applications omit a monetization manifest. The receiver
		// owns its active bundle and never accepts a different source key.
		if key, exists := req.Metadata["bundle_key"]; exists && key != bundleKey {
			return nil, fmt.Errorf("release bundle differs from this website")
		}
		req.Metadata["bundle_key"] = bundleKey
	}

	etag, size, headContentType, err := storage.HeadObject(ctx, bucket, req.ObjectKey)
	if err != nil {
		return nil, err
	}
	if err := req.validateWindowsCommit(bundleKey, size); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.SHA256) != "" || strings.TrimSpace(req.SHA512) != "" {
		if err := verifyStoredObjectBytes(ctx, storage, bucket, req.ObjectKey, size, req.SHA256, req.SHA512); err != nil {
			return nil, fmt.Errorf("verify uploaded artifact bytes: %w", err)
		}
	}

	metadataBytes, err := json.Marshal(req.Metadata)
	if err != nil {
		return nil, fmt.Errorf("marshal metadata: %w", err)
	}

	contentType := strings.TrimSpace(req.ContentType)
	if contentType == "" {
		contentType = headContentType
	}

	appKey := strings.TrimSpace(req.AppKey)

	query := `
		INSERT INTO download_artifacts (
			bundle_key, app_key, provider, bucket, object_key, etag, size_bytes, sha256, sha512,
			release_id, git_commit_hash, content_type, original_filename, platform, release_version, metadata, updated_at
		) VALUES ($1,$2,'s3',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15, NOW())
		ON CONFLICT (bundle_key, bucket, object_key) DO NOTHING
		RETURNING id, bundle_key, app_key, provider, bucket, object_key, etag, size_bytes, sha256, sha512,
		          release_id, git_commit_hash, content_type, original_filename, platform, release_version, metadata, created_at, updated_at
	`

	row := s.db.QueryRowContext(ctx, query,
		bundleKey,
		normalizeOptionalString(&appKey),
		bucket,
		strings.TrimSpace(req.ObjectKey),
		normalizeOptionalString(&etag),
		size,
		normalizeOptionalString(&req.SHA256),
		normalizeOptionalString(&req.SHA512),
		normalizeOptionalString(&req.ReleaseID),
		normalizeOptionalString(&req.GitCommitHash),
		normalizeOptionalString(&contentType),
		normalizeOptionalString(&req.OriginalFilename),
		normalizeOptionalString(&req.Platform),
		normalizeOptionalString(&req.ReleaseVersion),
		metadataBytes,
	)

	var t ArtifactScanTargets
	if err := row.Scan(t.ScanDest()...); err == sql.ErrNoRows {
		// A retry for the same immutable object is safe only when its observed
		// bytes and declared identity are exactly the same. The existing row is
		// returned unchanged; no release metadata is overwritten.
		existing, lookupErr := s.getArtifactByObject(ctx, bundleKey, bucket, strings.TrimSpace(req.ObjectKey))
		if lookupErr != nil {
			return nil, lookupErr
		}
		if existing == nil || !sameImmutableObject(*existing, size, req.SHA256, req.SHA512, etag, appKey, contentType, req.OriginalFilename, req.Platform, req.ReleaseVersion) ||
			!reflect.DeepEqual(existing.Metadata["linux_appimage_proof"], req.Metadata["linux_appimage_proof"]) ||
			existing.ReleaseID != strings.TrimSpace(req.ReleaseID) || existing.GitCommitHash != strings.TrimSpace(req.GitCommitHash) ||
			!sameReleaseMetadata(existing.Metadata, req.Metadata) {
			return nil, fmt.Errorf("%w: %s/%s", ErrImmutableArtifactConflict, bucket, req.ObjectKey)
		}
		return existing, nil
	} else if err != nil {
		return nil, err
	}
	artifact := t.Hydrate()

	return &artifact, nil
}

func verifyStoredObjectBytes(ctx context.Context, storage Storage, bucket, objectKey string, expectedSize int64, expectedSHA256, expectedSHA512 string) error {
	reader, ok := storage.(ObjectReader)
	if !ok {
		return fmt.Errorf("storage provider does not support byte reads")
	}
	body, declaredSize, _, err := reader.ReadObject(ctx, bucket, objectKey)
	if err != nil {
		return err
	}
	if body == nil {
		return fmt.Errorf("storage provider returned an empty object reader")
	}
	defer body.Close()

	sha256Hash, sha512Hash := sha256.New(), sha512.New()
	var source io.Reader = body
	if expectedSize > 0 && expectedSize < 1<<62 {
		source = io.LimitReader(body, expectedSize+1)
	}
	count, err := io.Copy(io.MultiWriter(sha256Hash, sha512Hash), source)
	if err != nil {
		return err
	}
	if expectedSize > 0 && count != expectedSize {
		return fmt.Errorf("object size %d differs from HEAD size %d", count, expectedSize)
	}
	if declaredSize > 0 && count != declaredSize {
		return fmt.Errorf("object size %d differs from GET content length %d", count, declaredSize)
	}
	if expectedSHA256 = strings.TrimSpace(expectedSHA256); expectedSHA256 != "" {
		actual := hex.EncodeToString(sha256Hash.Sum(nil))
		if !digestEqual(actual, expectedSHA256) {
			return fmt.Errorf("object SHA256 %q does not match expected digest", actual)
		}
	}
	if expectedSHA512 = strings.TrimSpace(expectedSHA512); expectedSHA512 != "" {
		actual := base64.StdEncoding.EncodeToString(sha512Hash.Sum(nil))
		if !digestEqual(actual, expectedSHA512) {
			return fmt.Errorf("object SHA512 %q does not match expected digest", actual)
		}
	}
	return nil
}

func digestEqual(actual, expected string) bool {
	actual = strings.TrimSpace(actual)
	expected = strings.TrimSpace(expected)
	if actual == "" || expected == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1 {
		return true
	}
	actualBytes, actualErr := decodeDigest(actual)
	expectedBytes, expectedErr := decodeDigest(expected)
	return actualErr == nil && expectedErr == nil && subtle.ConstantTimeCompare(actualBytes, expectedBytes) == 1
}

func decodeDigest(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "sha512:")
	value = strings.TrimPrefix(value, "sha256:")
	if len(value) == 64 || len(value) == 128 {
		return hex.DecodeString(value)
	}
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return hex.DecodeString(value)
}

func sameImmutableObject(existing Artifact, observedSize int64, sha256, sha512, etag, appKey, contentType, filename, platform, releaseVersion string) bool {
	if existing.SizeBytes != observedSize || strings.TrimSpace(existing.ETag) != strings.TrimSpace(etag) {
		return false
	}
	return strings.TrimSpace(existing.AppKey) == strings.TrimSpace(appKey) &&
		strings.TrimSpace(existing.ContentType) == strings.TrimSpace(contentType) &&
		strings.TrimSpace(existing.OriginalFilename) == strings.TrimSpace(filename) &&
		strings.TrimSpace(existing.Platform) == strings.TrimSpace(platform) &&
		strings.TrimSpace(existing.ReleaseVersion) == strings.TrimSpace(releaseVersion) &&
		strings.EqualFold(strings.TrimSpace(existing.SHA256), strings.TrimSpace(sha256)) &&
		(strings.TrimSpace(existing.SHA512) == strings.TrimSpace(sha512) || digestEqual(existing.SHA512, sha512))
}

func (s *Service) getArtifactByObject(ctx context.Context, bundleKey, bucket, objectKey string) (*Artifact, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, bundle_key, app_key, provider, bucket, object_key, etag, size_bytes, sha256, sha512,
		       release_id, git_commit_hash, content_type, original_filename, platform, release_version, metadata, created_at, updated_at
		FROM download_artifacts
		WHERE bundle_key = $1 AND bucket = $2 AND object_key = $3
		LIMIT 1
	`, bundleKey, bucket, objectKey)
	var t ArtifactScanTargets
	if err := row.Scan(t.ScanDest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	artifact := t.Hydrate()
	return &artifact, nil
}

func (s *Service) GetArtifact(ctx context.Context, bundleKey string, id int64) (*Artifact, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.GetArtifact(ctx, bundleKey, id)
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT id, bundle_key, app_key, provider, bucket, object_key, etag, size_bytes, sha256, sha512,
		       release_id, git_commit_hash, content_type, original_filename, platform, release_version, metadata, created_at, updated_at
		FROM download_artifacts
		WHERE bundle_key = $1 AND id = $2
		LIMIT 1
	`, bundleKey, id)

	var t ArtifactScanTargets
	if err := row.Scan(t.ScanDest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	artifact := t.Hydrate()

	return &artifact, nil
}

func (s *Service) ListArtifacts(ctx context.Context, bundleKey string, query, platform, appKey string, page, pageSize int) (*ListArtifactsResult, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.ListArtifacts(ctx, bundleKey, query, platform, appKey, page, pageSize)
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}

	query = strings.TrimSpace(query)
	platform = strings.TrimSpace(platform)
	appKey = strings.TrimSpace(appKey)

	where := []string{"bundle_key = $1"}
	args := []interface{}{bundleKey}

	if platform != "" {
		args = append(args, platform)
		where = append(where, fmt.Sprintf("platform = $%d", len(args)))
	}

	if appKey != "" {
		args = append(args, appKey)
		where = append(where, fmt.Sprintf("app_key = $%d", len(args)))
	}

	if query != "" {
		like := "%" + strings.ToLower(query) + "%"
		args = append(args, like)
		param := len(args)
		where = append(where, fmt.Sprintf("(LOWER(original_filename) LIKE $%d OR LOWER(object_key) LIKE $%d OR LOWER(release_version) LIKE $%d)", param, param, param))
	}

	whereClause := strings.Join(where, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM download_artifacts WHERE %s`, whereClause), args...).Scan(&total); err != nil {
		return nil, err
	}

	offset := (page - 1) * pageSize
	args = append(args, pageSize, offset)

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, bundle_key, app_key, provider, bucket, object_key, etag, size_bytes, sha256, sha512,
		       release_id, git_commit_hash, content_type, original_filename, platform, release_version, metadata, created_at, updated_at
		FROM download_artifacts
		WHERE %s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := &ListArtifactsResult{
		Artifacts: []Artifact{},
		Page:      page,
		PageSize:  pageSize,
		Total:     total,
	}

	for rows.Next() {
		var t ArtifactScanTargets
		if err := rows.Scan(t.ScanDest()...); err != nil {
			return nil, err
		}
		result.Artifacts = append(result.Artifacts, t.Hydrate())
	}

	return result, nil
}

// ListArtifactsByApp returns artifacts for a specific app/platform with is_current flags
// indicating which artifact is currently active (linked in download_assets).
func (s *Service) ListArtifactsByApp(ctx context.Context, bundleKey, appKey, platform string, page, pageSize int) (*ListArtifactsResult, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.ListArtifactsByApp(ctx, bundleKey, appKey, platform, page, pageSize)
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}

	appKey = strings.TrimSpace(appKey)
	platform = strings.TrimSpace(platform)

	if appKey == "" {
		return nil, fmt.Errorf("app_key is required")
	}

	where := []string{"a.bundle_key = $1", "a.app_key = $2"}
	args := []interface{}{bundleKey, appKey}

	if platform != "" {
		args = append(args, platform)
		where = append(where, fmt.Sprintf("a.platform = $%d", len(args)))
	}

	whereClause := strings.Join(where, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM download_artifacts a WHERE %s`, whereClause), args...).Scan(&total); err != nil {
		return nil, err
	}

	offset := (page - 1) * pageSize
	args = append(args, pageSize, offset)

	// Join with download_assets to determine which artifact is current for each platform
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT a.id, a.bundle_key, a.app_key, a.provider, a.bucket, a.object_key, a.etag, a.size_bytes, a.sha256, a.sha512,
		       a.release_id, a.git_commit_hash, a.content_type, a.original_filename, a.platform, a.release_version, a.metadata, a.created_at, a.updated_at,
		       CASE WHEN da.artifact_id = a.id THEN true ELSE false END AS is_current
		FROM download_artifacts a
		LEFT JOIN download_assets da ON da.bundle_key = a.bundle_key AND da.app_key = a.app_key AND da.platform = a.platform
		WHERE %s
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := &ListArtifactsResult{
		Artifacts: []Artifact{},
		Page:      page,
		PageSize:  pageSize,
		Total:     total,
	}

	for rows.Next() {
		var t ArtifactScanTargets
		var isCurrent sql.NullBool
		dest := append(t.ScanDest(), &isCurrent)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		a := t.Hydrate()
		a.IsCurrent = isCurrent.Valid && isCurrent.Bool
		result.Artifacts = append(result.Artifacts, a)
	}

	return result, nil
}

// GetCurrentArtifactByFilename returns the current artifact for an app/variant matching a filename.
func (s *Service) GetCurrentArtifactByFilename(ctx context.Context, bundleKey, appKey, variantKey, filename string) (*Artifact, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, err
	}
	if bound != s {
		return bound.GetCurrentArtifactByFilename(ctx, bundleKey, appKey, variantKey, filename)
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT da.id, da.bundle_key, da.app_key, da.provider, da.bucket, da.object_key,
		       da.etag, da.size_bytes, da.sha256, da.sha512, da.release_id, da.git_commit_hash, da.content_type,
		       da.original_filename, da.platform, da.release_version, da.metadata,
		       da.created_at, da.updated_at
		FROM download_artifacts da
		JOIN download_assets das ON das.artifact_id = da.id
		WHERE das.bundle_key = $1 AND das.app_key = $2 AND das.variant_key = $3
		  AND da.original_filename = $4
		LIMIT 1
	`, bundleKey, appKey, variantKey, filename)

	var t ArtifactScanTargets
	if err := row.Scan(t.ScanDest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	artifact := t.Hydrate()

	return &artifact, nil
}

func (s *Service) PresignGetArtifact(ctx context.Context, bundleKey string, artifact Artifact) (string, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return "", err
	}
	if bound != s {
		return bound.PresignGetArtifact(ctx, bundleKey, artifact)
	}
	settings, err := s.requireConfiguredSettings(ctx, bundleKey)
	if err != nil {
		return "", err
	}
	storage, err := s.resolveStorage(ctx, *settings)
	if err != nil {
		return "", err
	}

	ttl := time.Duration(settings.SignedURLTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}

	signedURL, err := storage.PresignGet(ctx, artifact.Bucket, artifact.ObjectKey, ttl)
	if err != nil {
		return "", err
	}
	return validatePresignedURL(signedURL)
}

// HeadArtifact checks if an artifact's S3 object is accessible.
func (s *Service) HeadArtifact(ctx context.Context, bundleKey string, artifact Artifact) error {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return err
	}
	if bound != s {
		return bound.HeadArtifact(ctx, bundleKey, artifact)
	}
	settings, err := s.requireConfiguredSettings(ctx, bundleKey)
	if err != nil {
		return err
	}
	storage, err := s.resolveStorage(ctx, *settings)
	if err != nil {
		return err
	}
	_, _, _, err = storage.HeadObject(ctx, artifact.Bucket, artifact.ObjectKey)
	return err
}

// ReadArtifact opens the provider object for byte-level verification. Callers
// own and must close the returned body.
func (s *Service) ReadArtifact(ctx context.Context, bundleKey string, artifact Artifact) (io.ReadCloser, int64, string, error) {
	bound, err := s.bindRequest(ctx)
	if err != nil {
		return nil, 0, "", err
	}
	if bound != s {
		return bound.ReadArtifact(ctx, bundleKey, artifact)
	}
	settings, err := s.requireConfiguredSettings(ctx, bundleKey)
	if err != nil {
		return nil, 0, "", err
	}
	storage, err := s.resolveStorage(ctx, *settings)
	if err != nil {
		return nil, 0, "", err
	}
	reader, ok := storage.(ObjectReader)
	if !ok {
		return nil, 0, "", fmt.Errorf("storage provider %q does not support byte reads", settings.Provider)
	}
	return reader.ReadObject(ctx, artifact.Bucket, artifact.ObjectKey)
}
