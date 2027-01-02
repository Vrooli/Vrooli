package entitlementclient

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fixedKeys []byte

func (k fixedKeys) Load(context.Context, string) ([]byte, error) { return k, nil }
func (k fixedKeys) Save(context.Context, string, []byte) error   { return nil }

func TestSupporterRecordAnswersOffline(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": "throwaway", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	record := SupporterRecord{Path: filepath.Join(t.TempDir(), "support", "supporter.json"), Keys: fixedKeys(jwks)}
	ctx := context.Background()
	now := time.Now().UTC()
	write := func(through string) string {
		t.Helper()
		token, err := Sign(Payload{UserIdentity: "buyer@example.test", Status: "inactive", Supporter: through, NotAfter: now.Add(time.Hour)}, "throwaway", key)
		if err != nil {
			t.Fatal(err)
		}
		if err := record.Save("buyer@example.test", LeaseRecord{Lease: token}); err != nil {
			t.Fatal(err)
		}
		return token
	}

	if got, err := record.Read(ctx, now); err != nil || got.Supporter || !got.CheckedAt.IsZero() {
		t.Fatalf("no account: %+v %v", got, err)
	}
	for _, through := range []string{SupporterBySupport, SupporterByPlan} {
		write(through)
		got, err := record.Read(ctx, now)
		if err != nil || !got.Supporter || got.Through != through || got.CheckedAt.IsZero() {
			t.Fatalf("%s: %+v %v", through, got, err)
		}
	}
	// The paid-feature window has closed, the support answer still holds.
	if got, err := record.Read(ctx, now.Add(SupporterMaxAge-time.Hour)); err != nil || !got.Supporter {
		t.Fatalf("long offline: %+v %v", got, err)
	}
	got, err := record.Read(ctx, now.Add(SupporterMaxAge+time.Hour))
	if !errors.Is(err, ErrSupportStale) || got.Supporter || got.CheckedAt.IsZero() {
		t.Fatalf("too old: %+v %v", got, err)
	}
	if got, err := record.Read(ctx, now.Add(-48*time.Hour)); err == nil || got.Supporter {
		t.Fatalf("clock wound back: %+v %v", got, err)
	}

	write("")
	if got, err := record.Read(ctx, now); err != nil || got.Supporter || got.CheckedAt.IsZero() {
		t.Fatalf("after a refund: %+v %v", got, err)
	}

	token := write("")
	parts := strings.Split(token, ".")
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(body), `"status":"inactive"`, `"status":"inactive","supporter":"support"`, 1)))
	if err := record.Save("", LeaseRecord{Lease: strings.Join(parts, ".")}); err != nil {
		t.Fatal(err)
	}
	if got, err := record.Read(ctx, now); !errors.Is(err, ErrLeaseSignature) || got.Supporter {
		t.Fatalf("tampered: %+v %v", got, err)
	}
	if err := os.WriteFile(record.Path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := record.Read(ctx, now); err == nil || got.Supporter {
		t.Fatalf("damaged: %+v %v", got, err)
	}
}
