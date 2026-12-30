package digitalocean

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/internal/provider"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

func fixture(t *testing.T, serve http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(serve)
	t.Cleanup(server.Close)
	return &Provider{BaseURL: server.URL, Token: func(context.Context) (string, error) { return "secret", nil }}
}

// The rental default image is the shared "ubuntu-24.04", but DigitalOcean names
// that image "ubuntu-24-04-x64" and refuses the dotted form with HTTP 422, so
// Create must translate it before sending.
func TestCreateSendsDigitalOceanImageSlug(t *testing.T) {
	var gotImage string
	p := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/droplets" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			Image any `json:"image"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotImage, _ = body.Image.(string)
		_, _ = w.Write([]byte(`{"droplet":{"id":7,"region":{"slug":"ams3"},"size":{"slug":"s-1vcpu-1gb","price_hourly":"0.00893","price_monthly":"6.00"},"image":{"slug":"ubuntu-24-04-x64"}}}`))
	})
	created, err := p.Create(context.Background(), provider.Spec{Region: "ams3", Size: "s-1vcpu-1gb", Image: "ubuntu-24.04", IPv4: true})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if gotImage != "ubuntu-24-04-x64" {
		t.Fatalf("create sent image %q, want the DigitalOcean slug", gotImage)
	}
	if created.Image != "ubuntu-24-04-x64" || created.ID != "7" {
		t.Fatalf("created %+v", created)
	}
}

func TestImageSlugLeavesOtherIdentifiersAlone(t *testing.T) {
	for in, want := range map[string]string{
		"ubuntu-24.04":     "ubuntu-24-04-x64",
		"ubuntu-22.04":     "ubuntu-22-04-x64",
		"ubuntu-24-04-x64": "ubuntu-24-04-x64",
		"12345678":         "12345678",
		"":                 "",
	} {
		if got := imageSlug(in); got != want {
			t.Fatalf("imageSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

// Create must carry the first-boot script that lets Bridge in to join the
// server, or a rented server is unreachable. DigitalOcean runs a plain-text
// user-data value through cloud-init.
func TestCreateSendsTheFirstBootScript(t *testing.T) {
	var got string
	p := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			UserData string `json:"user_data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		got = body.UserData
		_, _ = w.Write([]byte(`{"droplet":{"id":9,"region":{"slug":"ams3"},"size":{"slug":"s-1vcpu-512mb-10gb","price_hourly":"0.00595","price_monthly":"4.00"},"image":{"slug":"ubuntu-24-04-x64"}}}`))
	})
	script := "#!/bin/sh\nset -eu\nkey='ssh-ed25519 AAAATEST'\n"
	if _, err := p.Create(context.Background(), provider.Spec{Region: "ams3", Size: "s-1vcpu-512mb-10gb", Image: "ubuntu-24.04", IPv4: true, UserData: script}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got != script {
		t.Fatalf("create sent user_data %q, want the first-boot script", got)
	}
}

const onboardingKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBRIDGEFIRSTBOOTKEY"

// A rented server must be reachable the moment it boots: Bridge's onboarding
// key is registered once on the account and the droplet is made with it, so
// nothing depends on a user-data script.
func TestCreateRegistersAndAttachesTheOnboardingKey(t *testing.T) {
	var registered int
	var registeredKey string
	var attached []any
	mux := http.NewServeMux()
	mux.HandleFunc("GET /account/keys", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ssh_keys":[],"meta":{"total":0}}`))
	})
	mux.HandleFunc("POST /account/keys", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			PublicKey string `json:"public_key"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		registered, registeredKey = registered+1, body.PublicKey
		_, _ = w.Write([]byte(`{"ssh_key":{"id":42,"fingerprint":"aa:bb","public_key":"` + body.PublicKey + `"}}`))
	})
	mux.HandleFunc("POST /droplets", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SSHKeys []any `json:"ssh_keys"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		attached = body.SSHKeys
		_, _ = w.Write([]byte(`{"droplet":{"id":9,"region":{"slug":"ams3"},"size":{"slug":"s-1vcpu-512mb-10gb","price_hourly":"0.00595","price_monthly":"4.00"},"image":{"slug":"ubuntu-24-04-x64"}}}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	p := &Provider{BaseURL: server.URL, Token: func(context.Context) (string, error) { return "secret", nil }}

	if _, err := p.Create(context.Background(), provider.Spec{Region: "ams3", Size: "s-1vcpu-512mb-10gb", Image: "ubuntu-24.04", IPv4: true, SSHAuthorizedKey: onboardingKey}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if registered != 1 || registeredKey != onboardingKey {
		t.Fatalf("registered %d key(s), public_key %q, want one, the onboarding key", registered, registeredKey)
	}
	if len(attached) != 1 || attached[0] != "42" {
		t.Fatalf("droplet ssh_keys %v, want [42]", attached)
	}
}

// Registering the key is idempotent: a key already on the account is reused and
// never registered twice.
func TestCreateReusesAKeyAlreadyOnTheAccount(t *testing.T) {
	var registered int
	var attached []any
	mux := http.NewServeMux()
	mux.HandleFunc("GET /account/keys", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ssh_keys":[{"id":7,"fingerprint":"aa:bb","public_key":"` + onboardingKey + ` vrooli"}],"meta":{"total":1}}`))
	})
	mux.HandleFunc("POST /account/keys", func(w http.ResponseWriter, _ *http.Request) {
		registered++
		_, _ = w.Write([]byte(`{"ssh_key":{"id":99}}`))
	})
	mux.HandleFunc("POST /droplets", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SSHKeys []any `json:"ssh_keys"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		attached = body.SSHKeys
		_, _ = w.Write([]byte(`{"droplet":{"id":9,"region":{"slug":"ams3"},"size":{"slug":"s-1vcpu-512mb-10gb","price_hourly":"0.00595","price_monthly":"4.00"},"image":{"slug":"ubuntu-24-04-x64"}}}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	p := &Provider{BaseURL: server.URL, Token: func(context.Context) (string, error) { return "secret", nil }}

	if _, err := p.Create(context.Background(), provider.Spec{Region: "ams3", Size: "s-1vcpu-512mb-10gb", Image: "ubuntu-24.04", IPv4: true, SSHAuthorizedKey: onboardingKey}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if registered != 0 {
		t.Fatalf("registered the key %d time(s), want 0 (it is already there)", registered)
	}
	if len(attached) != 1 || attached[0] != "7" {
		t.Fatalf("droplet ssh_keys %v, want [7]", attached)
	}
}

func TestUnavailableCredentialIsTyped(t *testing.T) {
	missing := errors.New("missing")
	p := &Provider{Token: func(context.Context) (string, error) { return "", missing }}
	_, err := p.Describe(context.Background(), "12")
	if !errors.Is(err, provider.ErrProviderUnavailable) || !errors.Is(err, missing) {
		t.Fatalf("err = %v", err)
	}
}

func TestExactDropletRelease(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		released bool
	}{
		{"exact absence", 404, `{"id":"not_found","message":"missing"}`, true},
		{"proxy error", 404, "route not found", false},
		{"different error", 404, `{"id":"unauthorized"}`, false},
		{"forbidden", 403, `{"id":"not_found"}`, false},
		{"still present", 200, `{"droplet":{"id":42}}`, false},
		{"mismatched identity", 200, `{"droplet":{"id":52}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			p := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.Method+" "+r.URL.Path)
				if r.Method == http.MethodDelete {
					w.WriteHeader(204)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			for _, id := range []string{"0", "-42", "042", "../42", "42/other", " "} {
				if err := provider.DestroyAndVerify(context.Background(), p, id); err == nil {
					t.Fatal("invalid ID accepted")
				}
			}
			err := provider.DestroyAndVerify(context.Background(), p, "42")
			if (err == nil) != tc.released || len(calls) != 2 || calls[0] != "DELETE /droplets/42" || calls[1] != "GET /droplets/42" {
				t.Fatalf("calls=%v outcome=%v", calls, err)
			}
		})
	}
}

// A provider may send fewer rows than asked for, or leave the total out.
func TestChargesReadEveryPageOrFail(t *testing.T) {
	from := time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)
	line := `{"product":"Droplets","resource_id":"99","amount":"1.25","start_time":"2026-09-03T00:00:00Z","end_time":"2026-09-03T01:00:00Z"}`
	for name, tc := range map[string]struct {
		second string
		ok     bool
	}{
		"complete":  {`{"invoice_items":[` + line + `],"meta":{"total":2}}`, true},
		"cut short": {`{"invoice_items":[],"meta":{"total":2}}`, false},
		"no dates":  {`{"invoice_items":[{"product":"Droplets","resource_id":"99","amount":"1.25"}],"meta":{"total":2}}`, false},
		"no amount": {`{"invoice_items":[{"product":"Droplets","resource_id":"99","start_time":"2026-09-03T00:00:00Z","end_time":"2026-09-03T01:00:00Z"}],"meta":{"total":2}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				body := map[string]string{
					"/customers/my/invoices#1":     `{"invoices":[{"invoice_uuid":"new","invoice_period":"2026-09"},{"invoice_uuid":"old","invoice_period":"2025-01"}],"meta":{"total":2}}`,
					"/customers/my/invoices/new#1": `{"invoice_items":[{"product":"Kubernetes Clusters","amount":"9.00"}],"meta":{"total":2}}`,
					"/customers/my/invoices/new#2": tc.second,
				}[r.URL.Path+"#"+r.URL.Query().Get("page")]
				if body == "" {
					t.Errorf("unexpected read of %s", r.URL)
				}
				_, _ = w.Write([]byte(body))
			})
			got, err := p.Charges(context.Background(), from, from.Add(time.Hour))
			if !tc.ok {
				if err == nil || got != nil {
					t.Fatalf("accepted an incomplete bill: %v", got)
				}
				return
			}
			if err != nil || len(got) != 1 || got[0].ID != "99" || got[0].Amount.GetMicros() != 1_250_000 || got[0].Basis != sharedv1.Basis_BASIS_INVOICE {
				t.Fatalf("charges %+v, %v", got, err)
			}
		})
	}
}

func TestAListThatMovesOrLacksItsRowsFails(t *testing.T) {
	for name, body := range map[string]string{
		"missing list":     `{}`,
		"missing identity": `{"droplets":[{}]}`,
		"repeated page":    `{"droplets":[{"id":7}],"meta":{"total":2}}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := fixture(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
			if rows, err := p.List(context.Background()); err == nil || rows != nil {
				t.Fatalf("accepted an incomplete list: %v", rows)
			}
		})
	}
}
