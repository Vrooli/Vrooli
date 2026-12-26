package verification

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
)

func TestServiceAdmission(t *testing.T) {
	s, _ := fixtureService(t)
	// Ephemeral issuer and public key endpoint. No installed credentials.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"fixture","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, b64(key.N.Bytes()))
	}))
	defer jwks.Close()
	role := checkoutauth.Role
	s.verifier = role.NewVerifierWithJWKSURL(jwks.URL)
	h := router(s)
	s.dedicated = true
	checkout := router(s)
	isolated := httptest.NewRequest("GET", contract.CapacityPath, nil)
	isolated.Header.Set(contract.IsolationHeader, contract.DedicatedIsolation)
	refused := httptest.NewRecorder()
	h.ServeHTTP(refused, isolated)
	if refused.Code != http.StatusPreconditionFailed || refused.Header().Get(contract.IsolationHeader) != "" {
		t.Fatal("ordinary instance accepted a dedicated-only request")
	}
	for _, tt := range []struct {
		name  string
		field string
		value any
		allow bool
	}{
		{"verified", "", nil, true},
		{"wrong source", "sub", role.Principal("unsupported"), false},
		{"human", "actor_kind", "human", false},
		{"wrong audience", "aud", "scenario-authenticator:other", false},
		{"mixed audience", "aud", []string{role.Audience, "other"}, false},
		{"extra scope", "scope", []string{role.Scope, "device-control:read"}, false},
		{"missing scope", "scope", []string{}, false},
		{"expired", "exp", time.Now().Add(-time.Hour).Unix(), false},
		{"wrong issuer", "iss", "other", false},
		{"bad signature", "", nil, false},
		{"header only", "", nil, false},
		{"duplicated bearer", "", nil, false},
		{"browser with service token", "", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			claims := map[string]any{"iss": "scenario-authenticator", "sub": role.Principal(commerce), "actor_kind": "service", "scope": []string{role.Scope}, "aud": role.Audience, "exp": time.Now().Add(5 * time.Minute).Unix()}
			if tt.field != "" {
				claims[tt.field] = tt.value
			}
			payload, _ := json.Marshal(claims)
			signing := b64([]byte(`{"alg":"RS256","kid":"fixture","typ":"JWT"}`)) + "." + b64(payload)
			sum := sha256.Sum256([]byte(signing))
			signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
			if err != nil {
				t.Fatal(err)
			}
			if tt.name == "bad signature" {
				signature[0] ^= 1
			}
			token := signing + "." + b64(signature)
			r := httptest.NewRequest("GET", contract.CapacityPath, nil)
			if tt.name != "header only" {
				r.Header.Set("Authorization", "Bearer "+token)
			} else {
				r.Header.Set("X-Vrooli-Local-HTTP-Role", "owner")
			}
			if tt.name == "duplicated bearer" {
				r.Header.Add("Authorization", "Bearer "+token)
			}
			if tt.name == "browser with service token" {
				r.Header.Set("Sec-Fetch-Site", "cross-site")
			}
			for _, server := range []http.Handler{h, checkout} {
				w := httptest.NewRecorder()
				server.ServeHTTP(w, r)
				if (tt.allow && w.Code != 200) || (!tt.allow && w.Code != 401 && w.Code != 403) || strings.Contains(w.Body.String(), token) {
					t.Fatalf("isolation %q authority status %d", r.Header.Get(contract.IsolationHeader), w.Code)
				}
				r.Header.Set(contract.IsolationHeader, contract.DedicatedIsolation)
			}
		})
	}
}

func TestLocalInterfaceAndOwnerSocketShareReportsButExcludeCheckout(t *testing.T) { // [REQ:DVC-P0-029] [REQ:DVC-P0-032]
	s, _ := fixtureService(t)
	count := 0
	s.execute = func(_ context.Context, _ contract.Input, r *contract.Report, _ source) map[string][]byte {
		count++
		r.Status, r.Reason = contract.Unavailable, "worker_unavailable"
		return map[string][]byte{"desktop": []byte("owner fixture pixels")}
	}
	h := router(s)
	namespace := "verification-fixture-" + uuid.NewString()
	listener, err := localhttp.Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: h, ReadHeaderTimeout: time.Second}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	defer func() { _ = server.Close(); <-done }()
	client := &http.Client{Transport: localhttp.NewTransport(namespace, false), Timeout: 3 * time.Second}
	capacity, err := client.Get(localhttp.BaseURL + contract.CapacityPath)
	if err != nil {
		t.Fatal(err)
	}
	capacity.Body.Close()
	if capacity.StatusCode != http.StatusForbidden {
		t.Fatal("owner saw pooled service-order capacity")
	}
	probe, err := client.Post(localhttp.BaseURL+contract.PreflightPath, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	probe.Body.Close()
	if probe.StatusCode != http.StatusForbidden {
		t.Fatal("owner used the service-only preflight endpoint")
	}
	erase, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, localhttp.BaseURL+contract.Path, nil)
	erase.Header.Set("Idempotency-Key", "service-order:"+uuid.NewString()+":job:"+uuid.NewString())
	refusal, err := client.Do(erase)
	if err != nil {
		t.Fatal(err)
	}
	refusal.Body.Close()
	if refusal.StatusCode != http.StatusForbidden {
		t.Fatal("owner used checkout erasure")
	}
	body := []byte(`{"url":"fixture://healthy","profile":"quick"}`)
	request, err := http.NewRequest("POST", localhttp.BaseURL+contract.Path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Idempotency-Key", "same-key")
	request.Header.Set("Content-Type", "application/json")
	// An approved desktop window keeps its original browser origin when
	// the owner transport changes the HTTP authority to owner.vrooli.local.
	request.Header.Set("Origin", "http://127.0.0.1:21635")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	reply, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	var owner contract.Report
	if reply.StatusCode != 200 || json.NewDecoder(reply.Body).Decode(&owner) != nil || owner.ID == "" {
		t.Fatalf("owner admission %d", reply.StatusCode)
	}
	ui := httptest.NewRequest(http.MethodPost, contract.Path, bytes.NewReader(body))
	ui.Header.Set("Origin", "http://"+ui.Host)
	ui.Header.Set("Sec-Fetch-Site", "same-origin")
	ui.Header.Set("Content-Type", "application/json")
	ui.Header.Set("Idempotency-Key", "same-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, ui)
	var replay contract.Report
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &replay) != nil || replay.ID != owner.ID || count != 1 {
		t.Fatalf("same-origin page did not reuse the owner report: HTTP %d", rec.Code)
	}
	for _, header := range []struct{ name, value string }{
		{"Sec-Fetch-Site", "cross-site"},
		{"Origin", "https://unrelated.invalid"},
		{"X-Agent-Identity-Token", "not-an-agent"},
		{"Authorization", "Bearer invalid"},
		{contract.SiteBindingHeader, strings.Repeat("a", 64)},
		{contract.OwnerHeader, strings.Repeat("a", 64)},
	} {
		req := httptest.NewRequest(http.MethodGet, contract.Path+"/"+owner.ID, nil)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set(header.name, header.value)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 && rec.Code != 403 {
			t.Errorf("%s admitted to owner report: HTTP %d", header.name, rec.Code)
		}
	}
	commerceReply := call(h, "POST", contract.Path, "same-key", body)
	var serviceRun contract.Report
	if commerceReply.Code != 200 || json.Unmarshal(commerceReply.Body.Bytes(), &serviceRun) != nil || owner.ID == serviceRun.ID || count != 2 {
		t.Fatal("claims crossed owner boundary")
	}
	for _, end := range []string{"", "/evidence/desktop"} {
		if got := call(h, "GET", contract.Path+"/"+owner.ID+end, "", nil); got.Code != 404 {
			t.Fatal("commerce saw local report")
		}
		got, err := client.Get(localhttp.BaseURL + contract.Path + "/" + serviceRun.ID + end)
		if err != nil {
			t.Fatal(err)
		}
		_ = got.Body.Close()
		if got.StatusCode != 404 {
			t.Fatal("owner saw commercial report")
		}
	}
	list, err := client.Get(localhttp.BaseURL + contract.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer list.Body.Close()
	rows, err := io.ReadAll(list.Body)
	if err != nil || bytes.Contains(rows, []byte(serviceRun.ID)) || !bytes.Contains(rows, []byte(owner.ID)) {
		t.Fatal("list not scoped")
	}
}

func TestRejectedBeforeLaunch(t *testing.T) {
	s, _ := fixtureService(t)
	s.origins = []string{"https://approved.example"}
	s.execute = func(context.Context, contract.Input, *contract.Report, source) map[string][]byte {
		t.Fatal("launched on invalid input")
		return nil
	}
	h := router(s)
	for _, tc := range []struct {
		url, key string
		want     int
	}{
		{"fixture://healthy", "", 400},
		{"fixture://healthy", "bad key", 400},
		{"https://127.0.0.1", "test", 400},
		{"file:///etc/passwd", "test", 400},
		{"https://approved.example.local", "test", 400},
		{"https://approved.example.evil.com", "test", 403},
		{"https://other.example", "test", 403},
	} {
		body, _ := json.Marshal(contract.Input{URL: tc.url, Profile: "quick"})
		if got := call(h, "POST", contract.Path, tc.key, body); got.Code != tc.want {
			t.Errorf("%s got %d expected %d", tc.url, got.Code, tc.want)
		}
	}
	empty := call(h, "GET", contract.Path, "", nil)
	if strings.TrimSpace(empty.Body.String()) != `{"verifications":[]}` {
		t.Fatal("rejected jobs were stored")
	}
}

func TestMissingBrowserIsNotAWebsiteFailure(t *testing.T) { // [REQ:DVC-P0-029]
	s, _ := fixtureService(t)
	s.execute = worker{}.execute
	result := call(router(s), "POST", contract.Path, "no-runtime", []byte(`{"url":"fixture://healthy","profile":"quick"}`))
	var report contract.Report
	if result.Code != 200 || json.Unmarshal(result.Body.Bytes(), &report) != nil || report.Status != contract.Unavailable || len(report.Evidence) != 0 || report.Reason != "worker_unavailable" {
		t.Fatal(result.Body.String())
	}
}
