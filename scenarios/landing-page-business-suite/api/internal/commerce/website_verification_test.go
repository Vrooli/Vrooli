package commerce

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/bundle"
)

type verificationTestToken string

func (token verificationTestToken) Token(context.Context) (string, error) { return string(token), nil }

func TestWebsiteVerificationRejectsUntrustedDestinationsAndUnfundedJobs(t *testing.T) {
	token := verificationTestToken("runner-only")
	for _, bad := range []string{"https://public.example", "http://example.org", "http://127.0.0.1/endpoint", "http://buyer@127.0.0.1", "http://127.0.0.1?admin", "http://127.0.0.1#private"} {
		_, err := NewWebsiteVerification(bad, token, nil)
		require.Error(t, err, bad)
	}
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer receiver.Close()
	runner, err := NewWebsiteVerification(receiver.URL, token, nil)
	require.NoError(t, err)
	order := ServiceOrder{ID: "order", JobID: "job", OfferID: WebsiteVerificationOffer, OfferVersion: 1, State: ServiceOrderAuthorized, Mode: serviceOrderSandboxMode, AuthorizationID: "authorization", JobInput: json.RawMessage(`{"url":"fixture://healthy","profile":"quick"}`)}
	require.NoError(t, order.bindSite(strings.Repeat("f", 64)))
	for _, mutate := range []func(*ServiceOrder){
		func(o *ServiceOrder) { o.workerScope = verificationScope{} },
		func(o *ServiceOrder) { o.Mode = "production" },
		func(o *ServiceOrder) { o.State = ServiceOrderCreated },
		func(o *ServiceOrder) { o.AuthorizationID = "" },
		func(o *ServiceOrder) { o.JobID = "" },
		func(o *ServiceOrder) { o.OfferVersion = 2 },
		func(o *ServiceOrder) {
			o.JobInput = json.RawMessage(`{"url":"fixture://healthy","profile":"quick","instructions":"navigate"}`)
		},
	} {
		bad := order
		mutate(&bad)
		_, err := runner.Verify(t.Context(), bad)
		require.Error(t, err)
	}
	redirect := httptest.NewServer(http.RedirectHandler(receiver.URL, http.StatusTemporaryRedirect))
	defer redirect.Close()
	runner, err = NewWebsiteVerification(redirect.URL, token, nil)
	require.NoError(t, err)
	result, err := runner.Verify(t.Context(), order)
	require.NoError(t, err)
	require.False(t, result.Passed)
	require.Zero(t, calls.Load())
}

func TestWebsiteVerificationRequiresCompleteEvidenceBeforeCapture(t *testing.T) {
	const key = "service-order:order:job:job"
	const id = "309f49fd-6ad9-4d1d-ace2-14dcc33f5530"
	const imagePath = verification.Path + "/" + id + "/evidence/desktop"
	input := verification.Input{URL: "fixture://healthy", Profile: "quick"}
	raw, err := json.Marshal(input)
	require.NoError(t, err)
	order := ServiceOrder{ID: "order", JobID: "job", State: ServiceOrderAuthorized, AuthorizationID: "authorization", Mode: serviceOrderSandboxMode, OfferID: WebsiteVerificationOffer, OfferVersion: 1, JobInput: raw}
	digest := serviceOrderBuyerDigest(strings.Repeat("f", 64))
	require.NoError(t, order.bindSite(digest))
	wantOwner, err := verification.OwnerFor(digest)
	require.NoError(t, err)
	require.NotEqual(t, digest, wantOwner)
	var imageData bytes.Buffer
	require.NoError(t, jpeg.Encode(&imageData, image.NewGray(image.Rect(0, 0, 1440, 900)), nil))
	fresh := func() verification.Report {
		report := verification.Report{ID: id, Key: key, URL: input.URL, Profile: input.Profile, InputSHA256: input.Fingerprint(), StartedAt: time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC), Status: verification.Passed, DurationMS: 123, Evidence: []verification.Evidence{{Viewport: "desktop", Path: imagePath, MediaType: "image/jpeg", SHA256: verification.Digest(imageData.Bytes()), Bytes: imageData.Len(), Width: 1440, Height: 900}}}
		for _, name := range input.RequiredChecks() {
			report.Checks = append(report.Checks, verification.Check{Viewport: "desktop", Name: name, Status: verification.Passed})
		}
		return report
	}
	for _, test := range []struct {
		name                            string
		change                          func(*verification.Report)
		status                          int
		imageStatus                     int
		pending                         bool
		complete                        bool
		images                          int32
		dedicated, late, differentLease bool
	}{
		{name: "complete", complete: true, images: 1},
		{name: "private recovery after drain", dedicated: true, complete: true, images: 1},
		{name: "dedicated admitted after drain", dedicated: true, late: true},
		{name: "evidence crossed lease", dedicated: true, differentLease: true, images: 1},
		{name: "failed check still delivers", change: func(r *verification.Report) { r.Status = verification.Failed; r.Checks[0].Status = verification.Failed }, complete: true, images: 1},
		{name: "checksum", change: func(r *verification.Report) { r.Evidence[0].SHA256 = strings.Repeat("0", 64) }, images: 1},
		{name: "other key", change: func(r *verification.Report) { r.Key = "another" }},
		{name: "other input", change: func(r *verification.Report) { r.InputSHA256 = strings.Repeat("0", 64) }},
		{name: "budget", change: func(r *verification.Report) { r.ProviderCostMicros = 1 }},
		{name: "timeout", change: func(r *verification.Report) { r.DurationMS = verification.MaxExecution.Milliseconds() + 1 }},
		{name: "unavailable", change: func(r *verification.Report) { r.Status = verification.Unavailable }},
		{name: "missing check", change: func(r *verification.Report) { r.Checks = r.Checks[1:] }},
		{name: "unbound path", change: func(r *verification.Report) { r.Evidence[0].Path = "/other" }},
		{name: "dimensions", change: func(r *verification.Report) { r.Evidence[0].Width++ }},
		{name: "capacity", status: 429, pending: true},
		{name: "in progress", status: 202, pending: true},
		{name: "evidence expired", imageStatus: 410, images: 1},
		{name: "evidence transport outage", imageStatus: 503, pending: true, images: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := fresh()
			if test.change != nil {
				test.change(&report)
			}
			cutoff := time.Now().UTC().Add(-time.Minute)
			if test.dedicated {
				report.StartedAt = cutoff.Add(-time.Minute)
				if test.late {
					report.StartedAt = cutoff
				}
			}
			var images atomic.Int32
			newServer := httptest.NewServer
			if test.dedicated {
				newServer = httptest.NewTLSServer
			}
			server := newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer runner-only" || r.Header.Get("Payment-Signature") != "" || r.Header.Get(verification.OwnerHeader) != wantOwner || r.Header.Get(verification.SiteBindingHeader) != "" {
					t.Error("runner received incorrect authority")
				}
				if test.dedicated {
					if r.Header.Get(verification.IsolationHeader) != verification.DedicatedIsolation {
						t.Error("dedicated worker precondition missing")
					}
					when := cutoff
					if test.differentLease && r.Method == "GET" {
						when = when.Add(time.Second)
					}
					w.Header().Set(verification.IsolationHeader, verification.DedicatedIsolation)
					w.Header().Set(verification.LeaseCutoffHeader, when.Format(time.RFC3339Nano))
				}
				switch r.Method + " " + r.URL.Path {
				case "POST " + verification.Path:
					body, _ := io.ReadAll(r.Body)
					if r.Header.Get("Idempotency-Key") != key || !bytes.Equal(body, raw) {
						t.Error("job identity or input changed")
					}
					if test.status != 0 {
						w.WriteHeader(test.status)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(report)
				case "GET " + imagePath:
					images.Add(1)
					if test.imageStatus != 0 {
						w.WriteHeader(test.imageStatus)
						return
					}
					w.Header().Set("Content-Type", "image/jpeg")
					_, _ = w.Write(imageData.Bytes())
				default:
					t.Errorf("unexpected runner call %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			var runner *WebsiteVerification
			var err error
			if test.dedicated {
				runner, err = NewDedicatedWebsiteVerification(server.URL, verificationTestToken("runner-only"), serverPEM(server))
			} else {
				runner, err = NewWebsiteVerification(server.URL, verificationTestToken("runner-only"), server.Client())
			}
			require.NoError(t, err)
			out, err := runner.Verify(t.Context(), order)
			require.Equal(t, test.images, images.Load())
			if test.pending {
				require.ErrorIs(t, err, ErrVerificationPending)
				require.Nil(t, out.Report)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.complete, out.Passed)
			if !test.complete {
				require.Nil(t, out.Report)
				require.Empty(t, out.ResultSHA256)
				return
			}
			require.True(t, out.ResultRequiresBuyerProof)
			require.Equal(t, "website-report:"+id, out.ReceiptID)
			require.Equal(t, verification.Digest(out.Report.ZIP), out.ResultSHA256)
			archive, err := zip.NewReader(bytes.NewReader(out.Report.ZIP), int64(len(out.Report.ZIP)))
			require.NoError(t, err)
			require.Len(t, archive.File, 2)
			require.NotContains(t, string(out.Report.ZIP), key)
			received, archivedImages, err := bundle.Read(out.Report.ZIP, input, out.ReceiptID, digest)
			require.NoError(t, err)
			require.Equal(t, id, received.ID)
			require.Equal(t, imageData.Bytes(), archivedImages["desktop"])
			_, _, err = bundle.Read(out.Report.ZIP, input, "website-report:other", digest)
			require.ErrorIs(t, err, bundle.ErrInvalid)
			changed := bytes.Clone(out.Report.ZIP)
			offset := bytes.Index(changed, imageData.Bytes())
			require.Greater(t, offset, 0)
			changed[offset] ^= 1
			_, _, err = bundle.Read(changed, input, out.ReceiptID, digest)
			require.ErrorIs(t, err, bundle.ErrInvalid)
			again, err := runner.Verify(t.Context(), order)
			require.NoError(t, err)
			require.Equal(t, out.ResultSHA256, again.ResultSHA256)
		})
	}
}

func TestWebsiteVerificationCapacityNeedsScopedFreshObservation(t *testing.T) {
	replies := []struct {
		status int
		body   string
		want   verification.Capacity
	}{
		{200, `{"status":"ready","slots":3,"available":1}`, verification.Capacity{Status: "ready", Slots: 3, Available: 1}},
		{200, `{"status":"busy","slots":3,"available":0}`, verification.Capacity{Status: "busy", Slots: 3}},
		{200, `{"status":"ready","slots":3,"available":6}`, verification.Capacity{Status: verification.Unavailable}},
		{200, `{"status":"ready","slots":3,"available":1,"origins":["https://private.invalid"]}`, verification.Capacity{Status: verification.Unavailable}},
		{200, `{"status":"ready","slots":3,"available":1}{}`, verification.Capacity{Status: verification.Unavailable}},
		{503, `{"status":"ready","slots":3,"available":1}`, verification.Capacity{Status: verification.Unavailable}},
	}
	var calls atomic.Int32
	runner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := int(calls.Add(1) - 1)
		if index >= len(replies) || r.Method != http.MethodGet || r.URL.RequestURI() != verification.CapacityPath ||
			r.Header.Get("Authorization") != "Bearer runner-only" || r.Header.Get("Idempotency-Key") != "" || r.Header.Get(verification.OwnerHeader) != "" || r.ContentLength != 0 {
			t.Error("capacity read was not a scoped, bodyless observation")
			http.Error(w, "invalid", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(replies[index].status)
		_, _ = io.WriteString(w, replies[index].body)
	}))
	defer runner.Close()
	website, err := NewWebsiteVerification(runner.URL, verificationTestToken("runner-only"), runner.Client())
	require.NoError(t, err)
	for _, reply := range replies {
		require.Equal(t, reply.want, website.Capacity(t.Context()))
	}
	require.Equal(t, int32(len(replies)), calls.Load())
	noToken, err := NewWebsiteVerification(runner.URL, verificationTestToken(""), runner.Client())
	require.NoError(t, err)
	require.Equal(t, verification.Capacity{Status: verification.Unavailable}, noToken.Capacity(t.Context()))
}

func TestWebsiteVerificationPreflightSeparatesBuyerAndOrigin(t *testing.T) {
	proof := strings.Repeat("3", 64)
	digest := serviceOrderBuyerDigest(proof)
	job := verification.Input{URL: "https://example.com/release", Profile: "standard"}
	owner, err := verification.OwnerFor(digest)
	require.NoError(t, err)
	binding, err := verification.SiteBinding(digest, job)
	require.NoError(t, err)
	require.NotEqual(t, owner, binding)
	other, err := verification.OwnerFor(serviceOrderBuyerDigest(strings.Repeat("4", 64)))
	require.NoError(t, err)
	require.NotEqual(t, owner, other)
	runner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != verification.PreflightPath || r.Header.Get(verification.OwnerHeader) != owner || r.Header.Get(verification.SiteBindingHeader) != binding || r.Header.Get("Authorization") != "Bearer runner-only" {
			t.Error("preflight missing exact scoped owner or origin")
		}
		headers, _ := json.Marshal(r.Header)
		if bytes.Contains(headers, []byte(proof)) || bytes.Contains(headers, []byte(digest)) {
			t.Error("buyer proof crossed worker boundary")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ready","reason":"site_authorized"}`)
	}))
	defer runner.Close()
	v, err := NewWebsiteVerification(runner.URL, verificationTestToken("runner-only"), runner.Client())
	require.NoError(t, err)
	service := &ServiceOrders{inputs: map[serviceOrderOfferVersion]ServiceOrderBinding{{id: WebsiteVerificationOffer, version: 1}: v.Binding()}}
	check, err := service.VerificationSitePreflight(t.Context(), proof, job)
	require.NoError(t, err)
	require.Equal(t, "ready", check.Status)
	_, err = service.VerificationSitePreflight(t.Context(), "", job)
	require.ErrorIs(t, err, ErrServiceOrderBuyerProof)
}

func TestWebsiteVerificationDedicatedCapacityRequiresIsolationAndValidLease(t *testing.T) {
	valid := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
	for _, tc := range []struct {
		name, mode, cutoff string
		slots              int
		duplicate, ready   bool
	}{
		{"dedicated", verification.DedicatedIsolation, valid, 1, false, true},
		{"ordinary", "", valid, 1, false, false},
		{"expired", verification.DedicatedIsolation, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano), 1, false, false},
		{"overlong", verification.DedicatedIsolation, time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano), 1, false, false},
		{"noncanonical", verification.DedicatedIsolation, strings.TrimSuffix(valid, "Z") + "+00:00", 1, false, false},
		{"unset", verification.DedicatedIsolation, "", 1, false, false},
		{"duplicate", verification.DedicatedIsolation, valid, 1, true, false},
		{"shared slots", verification.DedicatedIsolation, valid, 2, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(verification.IsolationHeader) != verification.DedicatedIsolation {
					t.Error("missing dedicated-worker request")
				}
				if tc.mode != "" {
					w.Header().Set(verification.IsolationHeader, tc.mode)
				}
				if tc.cutoff != "" {
					w.Header().Set(verification.LeaseCutoffHeader, tc.cutoff)
				}
				if tc.duplicate {
					w.Header().Add(verification.LeaseCutoffHeader, valid)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(verification.Capacity{Status: "ready", Slots: tc.slots, Available: 1})
			}))
			defer server.Close()
			v, err := NewDedicatedWebsiteVerification(server.URL, verificationTestToken("runner-only"), serverPEM(server))
			require.NoError(t, err)
			actual := v.Capacity(t.Context())
			if tc.ready {
				require.Equal(t, verification.Ready, actual.Status)
			} else {
				require.Equal(t, verification.Capacity{Status: verification.Unavailable}, actual)
			}
		})
	}
}

func serverPEM(server *httptest.Server) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
}

func TestWebsiteVerificationDedicatedRequiresPinnedTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	token := verificationTestToken("runner-only")
	_, err := NewDedicatedWebsiteVerification(server.URL, token, nil)
	require.Error(t, err)
	_, err = NewDedicatedWebsiteVerification(strings.Replace(server.URL, "https://", "http://", 1), token, serverPEM(server))
	require.Error(t, err)
	_, err = NewDedicatedWebsiteVerification(server.URL, nil, serverPEM(server))
	require.Error(t, err)
}
