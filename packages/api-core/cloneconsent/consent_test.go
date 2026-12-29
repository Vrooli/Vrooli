package cloneconsent

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestAuthority(t *testing.T) (*Authority, time.Time, string) {
	t.Helper()
	dir := t.TempDir()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	revPath := filepath.Join(dir, "revocations.jsonl")
	auth, err := NewAuthority(key, revPath)
	if err != nil {
		t.Fatal(err)
	}
	return auth, time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), revPath
}

func validConsent(t *testing.T, auth *Authority, now time.Time, digest string) ConsentRecord {
	t.Helper()
	rec, err := auth.Issue(ConsentRecord{
		ConsentID: "vc-test-1", RightsHolder: "Test rights holder",
		SpeakerLabel: "synthetic-a", SourceOrigin: "synthetic-local-tts",
		SourceSHA256: digest, SourceText: "hello world",
		Attestation: "I consent to cloning this synthetic voice locally.",
		ExpiresAt:   now.Add(2 * time.Hour).Format(time.RFC3339),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestAuthorityIssueAndVerify(t *testing.T) {
	auth, now, _ := newTestAuthority(t)
	digest := SHA256Hex([]byte("source-bytes"))
	rec := validConsent(t, auth, now, digest)
	if rec.Signature == "" || rec.Schema != ConsentSchema || rec.Purpose != ConsentPurpose {
		t.Fatalf("unexpected record: %+v", rec)
	}
	if err := auth.Verify(rec, digest, now.Add(time.Minute)); err != nil {
		t.Fatalf("valid consent rejected: %v", err)
	}
}

func TestAuthorityRejectsTamperingAndDigestMismatch(t *testing.T) {
	auth, now, _ := newTestAuthority(t)
	digest := SHA256Hex([]byte("source-bytes"))
	rec := validConsent(t, auth, now, digest)

	if err := auth.Verify(rec, SHA256Hex([]byte("other-bytes")), now); !errors.Is(err, ErrConsentDigestMismatch) {
		t.Fatalf("digest mismatch err = %v", err)
	}
	tampered := rec
	tampered.RightsHolder = "Someone else"
	if err := auth.Verify(tampered, digest, now); !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("tampered record err = %v", err)
	}
	tampered = rec
	tampered.ExpiresAt = now.Add(500 * time.Hour).Format(time.RFC3339)
	if err := auth.Verify(tampered, digest, now); !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("tampered expiry err = %v", err)
	}
	otherAuth, _, _ := newTestAuthority(t)
	otherAuth.key[0] ^= 0xff
	if err := otherAuth.Verify(rec, digest, now); !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("wrong-authority err = %v", err)
	}
}

func TestAuthorityRefusesIncompleteConsentIssue(t *testing.T) {
	auth, now, _ := newTestAuthority(t)
	digest := SHA256Hex([]byte("source-bytes"))
	cases := []ConsentRecord{
		{ConsentID: "x", Attestation: "a", SourceSHA256: digest, ExpiresAt: now.Add(time.Hour).Format(time.RFC3339)},
		{ConsentID: "x", RightsHolder: "r", SourceSHA256: digest, ExpiresAt: now.Add(time.Hour).Format(time.RFC3339)},
		{ConsentID: "x", RightsHolder: "r", Attestation: "a", SourceSHA256: digest},
		{ConsentID: "x", RightsHolder: "r", Attestation: "a", SourceSHA256: digest, ExpiresAt: now.Add(-time.Hour).Format(time.RFC3339)},
		{ConsentID: "x", RightsHolder: "r", Attestation: "a", SourceSHA256: "short", ExpiresAt: now.Add(time.Hour).Format(time.RFC3339)},
	}
	for i, c := range cases {
		if _, err := auth.Issue(c, now); !errors.Is(err, ErrConsentInvalid) {
			t.Errorf("case %d: err = %v, want ErrConsentInvalid", i, err)
		}
	}
}

func TestAuthorityExpiryAndRevocation(t *testing.T) {
	auth, now, _ := newTestAuthority(t)
	digest := SHA256Hex([]byte("source-bytes"))
	rec := validConsent(t, auth, now, digest)
	if err := auth.Verify(rec, digest, now.Add(3*time.Hour)); !errors.Is(err, ErrConsentExpired) {
		t.Fatalf("expired err = %v", err)
	}
	if err := auth.Verify(rec, digest, now.Add(-time.Second)); !errors.Is(err, ErrConsentNotYetValid) {
		t.Fatalf("not-yet-valid err = %v", err)
	}
	if err := auth.Revoke(rec.ConsentID, "rights-holder-request", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := auth.Verify(rec, digest, now.Add(2*time.Minute)); !errors.Is(err, ErrConsentRevoked) {
		t.Fatalf("revoked err = %v", err)
	}
}

func TestAuthorityFailsClosedOnMalformedRevocationLog(t *testing.T) {
	auth, now, revPath := newTestAuthority(t)
	digest := SHA256Hex([]byte("source-bytes"))
	rec := validConsent(t, auth, now, digest)
	if err := os.WriteFile(revPath, []byte("{\"schema\":\"x\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := auth.Verify(rec, digest, now); !errors.Is(err, ErrAuthorityUnavailable) {
		t.Fatalf("malformed revocation log err = %v", err)
	}
}

func TestParseKeyRejectsBadInput(t *testing.T) {
	if _, err := ParseKey([]byte("not-hex")); err == nil {
		t.Fatal("expected error")
	}
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ParseKey(key)
	if err != nil || len(decoded) != 32 {
		t.Fatalf("generated key invalid: %v len=%d", err, len(decoded))
	}
}

func TestAuthorityRequiresScriptSynthesisScope(t *testing.T) {
	auth, now, _ := newTestAuthority(t)
	digest := SHA256Hex([]byte("source-bytes"))
	rec, err := auth.Issue(ConsentRecord{
		ConsentID: "vc-local-only", RightsHolder: "r", Attestation: "a",
		Scopes: []string{ScopeLocalClone}, SourceSHA256: digest,
		ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
	}, now)
	if err != nil {
		t.Fatalf("issue cloning-only record: %v", err)
	}
	if err := auth.Verify(rec, digest, now); !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("cloning-only scope err = %v, want ErrConsentInvalid", err)
	}
}
