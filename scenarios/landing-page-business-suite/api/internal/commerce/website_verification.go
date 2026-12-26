package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/verificationbundle"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

const WebsiteVerificationOffer = "website-verification"

var (
	ErrVerificationPending = errors.New("website verification is pending, retry the same order")
	errIncompleteReport    = verificationbundle.ErrIncomplete
)

type VerificationTokenSource interface {
	Token(context.Context) (string, error)
}

// WebsiteVerification runs only in the LPBS sandbox. The service identity is
// scoped to anonymous checks. Neither buyer proof nor payment data crosses
// into the Device Control request.
type WebsiteVerification struct {
	base       string
	http       *http.Client
	tokens     VerificationTokenSource
	workerPin  string
	dedicated  bool
	production bool
}

func NewWebsiteVerification(baseURL string, tokens VerificationTokenSource, client *http.Client) (*WebsiteVerification, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "http" || !isLoopbackHost(u.Hostname()) || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || tokens == nil {
		return nil, errors.New("website verification requires a loopback Device Control origin and a scoped token source")
	}
	if client == nil {
		client = &http.Client{}
	}
	local := *client
	local.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	origin := strings.TrimSuffix(u.String(), "/")
	return &WebsiteVerification{base: origin, workerPin: verification.Digest([]byte("loopback-fixture:" + origin)), http: &local, tokens: tokens}, nil
}

// NewDedicatedWebsiteVerification pins the public certificate delivered by
// the supervisor before a token can be sent, even after port reassignment.
func NewDedicatedWebsiteVerification(baseURL string, tokens VerificationTokenSource, certificatePEM []byte) (*WebsiteVerification, error) {
	if tokens == nil {
		return nil, errors.New("dedicated verification requires a scoped token source")
	}
	client, err := verification.DedicatedClient(baseURL, certificatePEM)
	if err != nil {
		return nil, err
	}
	// The public TLS leaf identifies this launch even if a later worker
	// occupies the same port. Only its digest enters the commercial store.
	return &WebsiteVerification{base: baseURL, workerPin: verification.Digest(certificatePEM), http: client, tokens: tokens, dedicated: true}, nil
}

func (v *WebsiteVerification) Binding() ServiceOrderBinding {
	return ServiceOrderBinding{OfferID: WebsiteVerificationOffer, Version: 1, PrivateResult: true, Verifier: v, Validate: func(raw json.RawMessage) error {
		_, err := verification.ParseInput(raw)
		return err
	}}
}

// Use one configured, pinned verifier for capacity, authorization, execution
// and cleanup. A missing pin must never look like ready capacity.
func (s *ServiceOrders) verificationWorker() *WebsiteVerification {
	binding := s.inputs[serviceOrderOfferVersion{id: WebsiteVerificationOffer, version: 1}]
	worker, _ := binding.Verifier.(*WebsiteVerification)
	if worker == nil || !validServiceOrderSHA256(worker.workerPin) {
		return nil
	}
	return worker
}

func (s *ServiceOrders) verificationWorkerPin() string {
	if w := s.verificationWorker(); w != nil {
		return w.workerPin
	}
	return ""
}

func (s *ServiceOrders) VerificationCapacity(ctx context.Context) verification.Capacity {
	return s.verificationWorker().Capacity(ctx)
}

func (v *WebsiteVerification) Capacity(ctx context.Context) verification.Capacity {
	unavailable := verification.Capacity{Status: verification.Unavailable}
	if v == nil {
		return unavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := v.request(ctx, http.MethodGet, verification.CapacityPath, "", verificationScope{}, nil, "application/json", 1024)
	if err != nil {
		return unavailable
	}
	var capacity verification.Capacity
	decoder := json.NewDecoder(bytes.NewReader(raw.data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&capacity) != nil || decoder.Decode(new(any)) != io.EOF || !capacity.Valid() {
		return unavailable
	}
	if v.dedicated && capacity.Slots != verification.LeasedWorkerSlots {
		return unavailable
	}
	return capacity
}

func (v *WebsiteVerification) Verify(ctx context.Context, order ServiceOrder) (ServiceOrderVerification, error) {
	if v == nil || order.Mode != orderMode(v.production) || v.production && (!v.dedicated || order.Door != ServiceOrderDoorX402) || order.State != ServiceOrderAuthorized || order.AuthorizationID == "" || order.OfferID != WebsiteVerificationOffer || order.OfferVersion != 1 || order.ID == "" || order.JobID == "" || !validServiceOrderSHA256(order.workerScope.owner) {
		return ServiceOrderVerification{}, errors.New("website verification requires an authorized matching order")
	}
	input, err := verification.ParseInput(order.JobInput)
	if v.production && input.Fixture() {
		return ServiceOrderVerification{}, errors.New("paid checks require website authorization")
	}
	if err != nil {
		return ServiceOrderVerification{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, verification.MaxExecution+10*time.Second)
	defer cancel()
	key := verificationWorkerKey(order.ID, order.JobID)
	report, body, err := v.collect(ctx, key, order.workerScope, input)
	if errors.Is(err, errIncompleteReport) {
		// A terminal runner failure voids the authorization. A website defect
		// with a complete report remains a valid delivery.
		return ServiceOrderVerification{ReceiptID: "website-unavailable:" + order.JobID}, nil
	}
	if err != nil {
		return ServiceOrderVerification{}, err
	}
	return ServiceOrderVerification{
		ReceiptID: "website-report:" + report.ID, Passed: true, ResultRequiresBuyerProof: true,
		ResultSHA256: verification.Digest(body),
		Report:       &VerificationReport{ID: report.ID, DurationMS: report.DurationMS, ProviderCostMicros: report.ProviderCostMicros, ZIP: body},
	}, nil
}

func (v *WebsiteVerification) collect(ctx context.Context, key string, scope verificationScope, input verification.Input) (verification.Report, []byte, error) {
	var report verification.Report
	raw, _ := json.Marshal(input)
	binding := scope.site
	if input.Fixture() != (binding == "") || binding != "" && !validServiceOrderSHA256(binding) {
		return report, nil, errIncompleteReport
	}
	reply, err := v.request(ctx, http.MethodPost, verification.Path, key, scope, raw, "application/json", 128<<10)
	if err != nil {
		return report, nil, err
	}
	if json.Unmarshal(reply.data, &report) != nil {
		return report, nil, errIncompleteReport
	}
	if report.Status == verification.Running {
		return report, nil, ErrVerificationPending
	}
	if v.dedicated && !report.StartedAt.Before(reply.cutoff) {
		return report, nil, errIncompleteReport
	}
	if (input.Fixture() && report.SiteGrant != nil) || (!input.Fixture() && (report.SiteGrant == nil || !report.SiteGrant.ValidFor(binding, input, report.StartedAt))) {
		return report, nil, errIncompleteReport
	}
	archive, err := verificationbundle.Build(input, key, report, func(path string) ([]byte, error) {
		data, err := v.request(ctx, http.MethodGet, path, "", verificationScope{owner: scope.owner}, nil, "image/jpeg", verification.MaxImage)
		if err != nil {
			return nil, err
		}
		if !reply.cutoff.Equal(data.cutoff) {
			return nil, errIncompleteReport
		}
		return data.data, nil
	})
	return report, archive, err
}

type verificationReply struct {
	data   []byte
	cutoff time.Time
}

func verificationWorkerKey(orderID, jobID string) string {
	return "service-order:" + orderID + ":job:" + jobID
}

// ReleaseWorkerEvidence never forwards a proof, digest or site address. A
// timeout is ambiguous, so the caller records success only after a scoped 204.
func (v *WebsiteVerification) ReleaseWorkerEvidence(ctx context.Context, orderID, jobID, digest string) error {
	owner, err := verification.OwnerFor(digest)
	if err != nil || !verification.ValidID(orderID) || !verification.ValidID(jobID) {
		return errIncompleteReport
	}
	_, err = v.request(ctx, http.MethodDelete, verification.Path, verificationWorkerKey(orderID, jobID), verificationScope{owner: owner}, nil, "application/json", 0)
	return err
}

func (v *WebsiteVerification) request(ctx context.Context, method, path, key string, scope verificationScope, body []byte, media string, limit int64) (*verificationReply, error) {
	req, err := http.NewRequestWithContext(ctx, method, v.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, errIncompleteReport
	}
	if v.dedicated {
		req.Header.Set(verification.IsolationHeader, verification.DedicatedIsolation)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if path != verification.CapacityPath {
		if !validServiceOrderSHA256(scope.owner) {
			return nil, errIncompleteReport
		}
		req.Header.Set(verification.OwnerHeader, scope.owner)
	}
	if scope.site != "" {
		req.Header.Set(verification.SiteBindingHeader, scope.site)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	token, err := v.tokens.Token(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return nil, ErrVerificationPending
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", media)
	response, err := v.http.Do(req)
	if err != nil {
		return nil, ErrVerificationPending
	}
	defer response.Body.Close()
	var cutoff time.Time
	if v.dedicated {
		isolation, deadline := response.Header.Values(verification.IsolationHeader), response.Header.Values(verification.LeaseCutoffHeader)
		if len(isolation) != 1 || isolation[0] != verification.DedicatedIsolation || len(deadline) != 1 {
			return nil, ErrVerificationPending
		}
		cutoff, err = time.Parse(time.RFC3339Nano, deadline[0])
		now := time.Now()
		if err != nil || cutoff.UTC().Format(time.RFC3339Nano) != deadline[0] || cutoff.IsZero() ||
			cutoff.After(now.Add(verification.MaxWorkerLease-verification.WorkerDrainWindow)) {
			return nil, ErrVerificationPending
		}
		// The worker atomically guards new claims. An older claim and its
		// evidence remain recoverable after drain, never a fresh preflight.
		if (path == verification.CapacityPath || path == verification.PreflightPath) && !now.Before(cutoff) {
			return nil, ErrVerificationPending
		}
	}
	if method == http.MethodDelete {
		if response.StatusCode != http.StatusNoContent {
			return nil, ErrVerificationPending
		}
		return &verificationReply{cutoff: cutoff}, nil
	}
	switch status := response.StatusCode; {
	case status == http.StatusAccepted || status == http.StatusTooManyRequests || status >= 500:
		return nil, ErrVerificationPending
	case status != http.StatusOK:
		return nil, errIncompleteReport
	}
	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || contentType != media {
		return nil, errIncompleteReport
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, ErrVerificationPending
	}
	if len(data) == 0 || int64(len(data)) > limit {
		return nil, errIncompleteReport
	}
	return &verificationReply{data: data, cutoff: cutoff}, nil
}
