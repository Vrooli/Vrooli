package entitlement

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/database"
	client "github.com/vrooli/vrooli/packages/entitlementclient-go"
	"image-tools/internal/access"
)

func TestDesktopPackageTrust(t *testing.T) {
	home, err := ParsePackage([]byte("{}"))
	if err != nil || home != nil || !home.AllowsBatch(t.Context()) {
		t.Fatal("standard installations stay free", err)
	}
	state := t.TempDir()
	installed, err := Packaged(state)
	if err != nil || installed != nil {
		t.Fatal("default home package must not contain a storefront key", err)
	}
	if entries, err := os.ReadDir(state); err != nil || len(entries) > 0 {
		t.Fatal("desktop state appeared in home build", err)
	}
	for _, raw := range []string{
		"null", "", "[]", "{} {}", `{"release":""}`,
		`{"release":"2026-01-01T00:00:00Z","jwks":{"keys":[]}}`,
		`{"release":"2026-01-01T00:00:00Z","jwks":{"keys":[{"d":"secret"}]}}`,
	} {
		if _, err := ParsePackage([]byte(raw)); err == nil {
			t.Error("accepted incomplete desktop trust")
		}
	}
}

func TestHouseholdGate(t *testing.T) {
	signer, err := consumeridentity.GenerateSigner("shop-test", "https://shop.test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	public, err := keys.JWKS()
	if err != nil {
		t.Fatal(err)
	}
	sign := func(status string, features []string) string {
		t.Helper()
		claims := client.Payload{UserIdentity: "household:fixture", PlanTier: "household", Status: status,
			Resource: "image-tools", Audience: "vrooli.desktop.household", Scopes: []string{"household-license"},
			AppEntitlements: []client.AppEntitlement{{AppKey: "image-tools", Status: status, Features: features, Limits: []client.Limit{{Key: "updates_through", Value: time.Now().AddDate(1, 0, 0).Unix()}}}},
			NotAfter:        time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)}
		token, err := client.Sign(claims, signer.KeyID, signer.Private)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	exercise(t, public, sign("active", []string{Batch}), sign("refunded", nil), sign("active", []string{Teach}))
}

func exercise(t *testing.T, public []byte, purchase, refund, missingBatch string) {
	t.Helper()
	manifest, err := json.Marshal(map[string]any{"release": time.Now().UTC(), "jwks": json.RawMessage(public)})
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{`"d":"private",`, `"bad":1,`} {
		if _, err := ParsePackage(bytes.Replace(manifest, []byte(`"kty":`), []byte(extra+`"kty":`), 1)); err == nil {
			t.Fatal("accepted extra key material")
		}
	}
	if _, err = ParsePackage(bytes.Replace(manifest, []byte(`"use":"sig"`), []byte(`"use":"enc"`), 1)); err == nil {
		t.Fatal("accepted encryption key for signing")
	}
	// The release file is configuration, never proof of a purchase.
	old := desktop
	defer func() { desktop = old }()
	desktop = manifest
	if _, err = Packaged("relative"); err == nil {
		t.Fatal("unanchored state directory")
	}
	configured, err := Packaged(t.TempDir())
	if err != nil || configured.AllowsBatch(t.Context()) {
		t.Fatal("configuration alone gave access", err)
	}
	install := func(dir string) *Store {
		t.Helper()
		s, err := ParsePackage(manifest)
		if err != nil || s == nil {
			t.Fatal(err)
		}
		s.Path = dir
		return s
	}
	check := func(ctx context.Context, s *Store, raw string, want int, expected string, wantBatch bool) {
		t.Helper()
		method := "GET"
		if raw != "" {
			method = "POST"
		}
		body, _ := json.Marshal(map[string]string{"token": raw})
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r := mux.NewRouter()
		Module(s).Mount(r)
		r.ServeHTTP(rec, req)
		if rec.Code != want || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("status %d, expected %d", rec.Code, want)
		}
		if strings.Contains(rec.Body.String(), purchase) || strings.Contains(rec.Body.String(), "household:") {
			t.Fatal("status disclosed receipt")
		}
		if want != 200 {
			return
		}
		var got status
		if json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Enabled != (s != nil) || got.Status != expected || got.Batch != wantBatch || s.AllowsBatch(ctx) != wantBatch {
			t.Fatalf("%+v wanted %q batch %t", got, expected, wantBatch)
		}
	}
	ctx := t.Context()
	check(ctx, nil, "", 200, "", true)
	check(ctx, nil, purchase, 403, "", true)
	first := install(t.TempDir())
	check(ctx, first, "", 200, "free", false)
	for _, blocked := range []context.Context{access.WithOwner(ctx, "shared"), access.WithCaller(ctx, access.Actor{Kind: "agent"}), access.WithGuest(ctx), database.WithTestMode(ctx)} {
		check(blocked, first, purchase, 403, "", false)
		check(blocked, first, "", 403, "", false)
	}
	check(ctx, first, "tampered", 422, "", false)
	check(ctx, first, strings.Repeat("!", 65537), 400, "", false)
	corrupt := install(t.TempDir())
	cache, err := client.NewFileLeaseStore(corrupt.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err = cache.Save(current, client.LeaseRecord{Lease: "corrupt"}); err != nil {
		t.Fatal(err)
	}
	check(ctx, corrupt, "", 200, "unavailable", false)
	check(ctx, corrupt, purchase, 200, "active", true)
	if err = cache.Save("household:fixture", client.LeaseRecord{Lease: purchase}); err != nil {
		t.Fatal(err)
	}
	check(ctx, corrupt, "", 200, "unavailable", false)
	check(ctx, install(t.TempDir()), missingBatch, 200, "not_included", false)
	check(ctx, first, purchase, 200, "active", true)
	check(ctx, first, missingBatch, 409, "", false)
	check(ctx, first, "", 200, "active", true)
	broken := install(t.TempDir())
	broken.Path = broken.Path + "/blocked"
	if err := os.WriteFile(broken.Path, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	check(ctx, broken, purchase, 503, "", false)
	if first.AllowsBatch(access.WithGuest(ctx)) || first.AllowsBatch(database.WithTestMode(ctx)) {
		t.Fatal("guest or test called a paid command")
	}
	second := install(t.TempDir())
	check(ctx, second, purchase, 200, "active", true)
	reboot := install(second.Path)
	check(ctx, reboot, "", 200, "active", true)
	reboot.Release = time.Now().AddDate(4, 0, 0)
	check(ctx, reboot, "", 200, "newer_release", false)
	check(ctx, second, refund, 200, "refunded", false)
	check(ctx, second, purchase, 409, "", false)
	check(ctx, install(second.Path), "", 200, "refunded", false)
	check(ctx, first, "", 200, "active", true)
	check(ctx, install(t.TempDir()), refund, 200, "refunded", false)
	// Only the app's lease files are present. Browser settings remain untouched.
	if files, err := os.ReadDir(second.Path); err != nil || len(files) == 0 {
		t.Fatal(err)
	}
}
