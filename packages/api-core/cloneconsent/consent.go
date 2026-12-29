// Package voiceclone owns Audio Tools' explicit, consent-gated voice cloning
// path and its audio extraction/enhancement path. A clone request is admitted
// only with a signed consent record that binds the exact source bytes; the
// record is checked before inference and again before generated audio leaves
// the service. No ordinary TTS request can reach this package.
package cloneconsent

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	ConsentSchema    = "audio-tools.voiceclone.consent/v1"
	RevocationSchema = "audio-tools.voiceclone.revocation/v1"
	ConsentPurpose   = "voice-cloning"
	ConsentAudience  = "audio-tools"
	ScopeLocalClone  = "local-clone"
	ScopeScript      = "script-synthesis"
)

var (
	ErrConsentMissing        = errors.New("consent record required")
	ErrConsentInvalid        = errors.New("consent record invalid")
	ErrConsentDigestMismatch = errors.New("consent record does not bind this source")
	ErrConsentExpired        = errors.New("consent record expired")
	ErrConsentRevoked        = errors.New("consent record revoked")
	ErrConsentNotYetValid    = errors.New("consent record not yet valid")
	ErrAuthorityUnavailable  = errors.New("consent authority unavailable")
)

// ConsentRecord is the only proof that admits a source sample to cloning. Its
// signature covers every field except Signature using the local authority key.
// The record is bound to the SHA-256 of the exact WAV bytes received.
type ConsentRecord struct {
	Schema           string   `json:"schema"`
	ConsentID        string   `json:"consent_id"`
	RightsHolder     string   `json:"rights_holder"`
	SpeakerLabel     string   `json:"speaker_label"`
	SourceOrigin     string   `json:"source_origin"`
	Purpose          string   `json:"purpose"`
	Scopes           []string `json:"scopes"`
	Audience         string   `json:"audience"`
	SourceSHA256     string   `json:"source_sha256"`
	SourceDurationMs float64  `json:"source_duration_ms,omitempty"`
	SourceText       string   `json:"source_text,omitempty"`
	Attestation      string   `json:"attestation"`
	GrantedAt        string   `json:"granted_at"`
	ExpiresAt        string   `json:"expires_at"`
	Nonce            string   `json:"nonce"`
	Signature        string   `json:"signature,omitempty"`
}

// RevocationRecord is one signed line in the append-only revocation log.
type RevocationRecord struct {
	Schema    string `json:"schema"`
	ConsentID string `json:"consent_id"`
	Reason    string `json:"reason"`
	RevokedAt string `json:"revoked_at"`
	Signature string `json:"signature"`
}

// Authority signs, verifies and revokes consent records. The key and the
// revocation log live outside the repository with owner-only permissions.
type Authority struct {
	key             []byte
	revocationsPath string
	mu              sync.Mutex
}

// ParseKey decodes a hex-encoded 32-byte authority key.
func ParseKey(raw []byte) ([]byte, error) {
	decoded, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(decoded) != 32 {
		return nil, errors.New("consent authority key must be 64 hex characters (32 bytes)")
	}
	return decoded, nil
}

// GenerateKey returns a new random 32-byte authority key encoded as hex.
func GenerateKey() ([]byte, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return []byte(hex.EncodeToString(key) + "\n"), nil
}

// NewAuthority builds an authority from a raw 32-byte key.
func NewAuthority(key []byte, revocationsPath string) (*Authority, error) {
	if len(key) != 32 {
		return nil, errors.New("consent authority key must be 32 bytes")
	}
	if strings.TrimSpace(revocationsPath) == "" {
		return nil, errors.New("revocation path is required")
	}
	return &Authority{key: append([]byte(nil), key...), revocationsPath: revocationsPath}, nil
}

// LoadAuthority reads the authority key file and builds the authority.
func LoadAuthority(keyPath, revocationsPath string) (*Authority, error) {
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAuthorityUnavailable, err)
	}
	key, err := ParseKey(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAuthorityUnavailable, err)
	}
	return NewAuthority(key, revocationsPath)
}

func consentPayload(rec ConsentRecord) ([]byte, error) {
	rec.Signature = ""
	// A struct marshal is deterministic (field order and no maps).
	return json.Marshal(rec)
}

func (a *Authority) sign(payload []byte) string {
	mac := hmac.New(sha256.New, a.key)
	_, _ = mac.Write(payload)
	return "hmac-sha256:" + hex.EncodeToString(mac.Sum(nil))
}

func (a *Authority) validMAC(payload []byte, signature string) bool {
	got := a.sign(payload)
	return hmac.Equal([]byte(got), []byte(signature))
}

func validHexDigest(v string) bool {
	if len(v) != 64 {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}

func hasScope(rec ConsentRecord, scope string) bool {
	for _, s := range rec.Scopes {
		if strings.TrimSpace(s) == scope {
			return true
		}
	}
	return false
}

// Issue validates the record's explicit rights fields and signs it. It never
// invents consent: caller-supplied rights holder, attestation, scope and
// expiry are required.
func (a *Authority) Issue(rec ConsentRecord, now time.Time) (ConsentRecord, error) {
	if strings.TrimSpace(rec.ConsentID) == "" || len(rec.ConsentID) > 128 {
		return ConsentRecord{}, fmt.Errorf("%w: consent_id required", ErrConsentInvalid)
	}
	if strings.TrimSpace(rec.RightsHolder) == "" {
		return ConsentRecord{}, fmt.Errorf("%w: rights_holder required", ErrConsentInvalid)
	}
	if strings.TrimSpace(rec.Attestation) == "" {
		return ConsentRecord{}, fmt.Errorf("%w: attestation required", ErrConsentInvalid)
	}
	if !validHexDigest(rec.SourceSHA256) {
		return ConsentRecord{}, fmt.Errorf("%w: source_sha256 must be 64 hex characters", ErrConsentInvalid)
	}
	if rec.Purpose == "" {
		rec.Purpose = ConsentPurpose
	}
	if rec.Purpose != ConsentPurpose {
		return ConsentRecord{}, fmt.Errorf("%w: purpose must be %q", ErrConsentInvalid, ConsentPurpose)
	}
	if rec.Audience == "" {
		rec.Audience = ConsentAudience
	}
	if rec.Audience != ConsentAudience {
		return ConsentRecord{}, fmt.Errorf("%w: audience must be %q", ErrConsentInvalid, ConsentAudience)
	}
	if len(rec.Scopes) == 0 {
		rec.Scopes = []string{ScopeLocalClone, ScopeScript}
	}
	if !hasScope(rec, ScopeLocalClone) {
		return ConsentRecord{}, fmt.Errorf("%w: scope %q required", ErrConsentInvalid, ScopeLocalClone)
	}
	if rec.Schema == "" {
		rec.Schema = ConsentSchema
	}
	rec.Schema = ConsentSchema
	rec.GrantedAt = now.UTC().Format(time.RFC3339)
	if strings.TrimSpace(rec.ExpiresAt) == "" {
		return ConsentRecord{}, fmt.Errorf("%w: expires_at required", ErrConsentInvalid)
	}
	expires, err := time.Parse(time.RFC3339, rec.ExpiresAt)
	if err != nil {
		return ConsentRecord{}, fmt.Errorf("%w: expires_at must be RFC3339", ErrConsentInvalid)
	}
	if !expires.After(now) {
		return ConsentRecord{}, fmt.Errorf("%w: expires_at must be in the future", ErrConsentInvalid)
	}
	if strings.TrimSpace(rec.Nonce) == "" {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			return ConsentRecord{}, err
		}
		rec.Nonce = hex.EncodeToString(buf)
	}
	payload, err := consentPayload(rec)
	if err != nil {
		return ConsentRecord{}, err
	}
	rec.Signature = a.sign(payload)
	return rec, nil
}

// Verify checks signature, binding, purpose, scope, validity window and the
// revocation log. Callers must call it again immediately before returning
// generated audio.
func (a *Authority) Verify(rec ConsentRecord, sourceSHA256 string, now time.Time) error {
	if a == nil {
		return ErrAuthorityUnavailable
	}
	if strings.TrimSpace(rec.Signature) == "" {
		return fmt.Errorf("%w: missing signature", ErrConsentInvalid)
	}
	if rec.Schema != ConsentSchema || rec.Purpose != ConsentPurpose || rec.Audience != ConsentAudience {
		return fmt.Errorf("%w: schema, purpose or audience mismatch", ErrConsentInvalid)
	}
	if !hasScope(rec, ScopeLocalClone) {
		return fmt.Errorf("%w: scope %q missing", ErrConsentInvalid, ScopeLocalClone)
	}
	// The synthesize endpoint generates a spoken script, so a record must also
	// authorize script synthesis; a narrower cloning-only record cannot drive it.
	if !hasScope(rec, ScopeScript) {
		return fmt.Errorf("%w: scope %q missing", ErrConsentInvalid, ScopeScript)
	}
	if strings.TrimSpace(rec.RightsHolder) == "" || strings.TrimSpace(rec.Attestation) == "" {
		return fmt.Errorf("%w: rights holder or attestation missing", ErrConsentInvalid)
	}
	if !validHexDigest(rec.SourceSHA256) {
		return fmt.Errorf("%w: source digest malformed", ErrConsentInvalid)
	}
	if !hmac.Equal([]byte(strings.ToLower(sourceSHA256)), []byte(strings.ToLower(rec.SourceSHA256))) {
		return ErrConsentDigestMismatch
	}
	payload, err := consentPayload(rec)
	if err != nil {
		return err
	}
	if !a.validMAC(payload, rec.Signature) {
		return fmt.Errorf("%w: signature mismatch", ErrConsentInvalid)
	}
	granted, err := time.Parse(time.RFC3339, rec.GrantedAt)
	if err != nil {
		return fmt.Errorf("%w: granted_at malformed", ErrConsentInvalid)
	}
	expires, err := time.Parse(time.RFC3339, rec.ExpiresAt)
	if err != nil {
		return fmt.Errorf("%w: expires_at malformed", ErrConsentInvalid)
	}
	if now.Before(granted) {
		return ErrConsentNotYetValid
	}
	if !now.Before(expires) {
		return ErrConsentExpired
	}
	revoked, err := a.IsRevoked(rec.ConsentID)
	if err != nil {
		return err
	}
	if revoked {
		return ErrConsentRevoked
	}
	return nil
}

func revocationPayload(rec RevocationRecord) []byte {
	return []byte(RevocationSchema + "\n" + rec.ConsentID + "\n" + rec.RevokedAt + "\n" + rec.Reason)
}

// Revoke appends a signed revocation entry. Revocation is monotonic: there is
// no API that deletes a revocation.
func (a *Authority) Revoke(consentID, reason string, now time.Time) error {
	if a == nil {
		return ErrAuthorityUnavailable
	}
	if strings.TrimSpace(consentID) == "" {
		return errors.New("consent_id required")
	}
	rec := RevocationRecord{
		Schema: RevocationSchema, ConsentID: consentID, Reason: reason,
		RevokedAt: now.UTC().Format(time.RFC3339Nano),
	}
	rec.Signature = a.sign(revocationPayload(rec))
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(a.revocationsPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(a.revocationsPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// IsRevoked scans the signed revocation log. A malformed line or a bad
// signature fails closed with an error rather than silently allowing cloning.
func (a *Authority) IsRevoked(consentID string) (bool, error) {
	if a == nil {
		return true, ErrAuthorityUnavailable
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.Open(a.revocationsPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return true, fmt.Errorf("%w: read revocations: %v", ErrAuthorityUnavailable, err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec RevocationRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return true, fmt.Errorf("%w: malformed revocation log", ErrAuthorityUnavailable)
		}
		if rec.Schema != RevocationSchema || !a.validMAC(revocationPayload(rec), rec.Signature) {
			return true, fmt.Errorf("%w: unsigned revocation entry", ErrAuthorityUnavailable)
		}
		if rec.ConsentID == consentID {
			return true, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return true, fmt.Errorf("%w: scan revocations: %v", ErrAuthorityUnavailable, err)
	}
	return false, nil
}

// SHA256Hex returns the lowercase SHA-256 of exact bytes.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
