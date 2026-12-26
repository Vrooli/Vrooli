package digitalocean

import (
	"context"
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
