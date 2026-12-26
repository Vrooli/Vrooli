package researchdesk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const (
	getCommissionPath = "/vrooli.research_desk.v1.activity.ActivityService/GetCommission"
	servicePrincipal  = "agent-manager-research-desk"
	serviceCredential = "scenario-authenticator/service-principal/" + servicePrincipal + "/research-desk"
)

// ReviewReader reads one commission through Research Desk's GetCommission
// owner API. It does not consult manager-written STATE.md headers.
type ReviewReader struct {
	ResolveURL    func(context.Context) (string, error)
	Authorization func(context.Context) (string, error)
	HTTPClient    *http.Client
}

func NewReviewReader() *ReviewReader {
	tokens := servicetoken.New(servicetoken.Config{
		Name: servicePrincipal,
		Credential: func(context.Context) (string, error) {
			store, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			id, err := credentialauthority.ParseIdentity(serviceCredential)
			if err != nil {
				return "", err
			}
			return store.Require(id, "credential")
		},
		Expect:       servicetoken.ExpectIdentity(servicePrincipal, "scenario-authenticator:research-desk", "research-desk:read"),
		MinRemaining: servicetoken.DefaultRefreshMargin,
	})
	return &ReviewReader{
		ResolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "research-desk")
		},
		Authorization: tokens.Authorization,
		HTTPClient:    &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

type commissionResponse struct {
	Commission struct {
		ID    string `json:"id"`
		State string `json:"state"`
	} `json:"commission"`
	Review *struct {
		Deadline struct {
			Value    *time.Time `json:"value"`
			Evidence struct {
				Known  bool   `json:"known"`
				Reason string `json:"reason"`
			} `json:"evidence"`
		} `json:"deadline"`
		Subjects []string `json:"subjects"`
	} `json:"retainedSupervisionReview"`
}

// GetRetainedReview returns the source-owned review schedule for one exact,
// live commission. Unknown, known-empty and timestamp-bearing schedules stay
// distinct in the returned value.
func (r *ReviewReader) GetRetainedReview(ctx context.Context, commissionID string) (domain.ManagedReviewSchedule, error) {
	var empty domain.ManagedReviewSchedule
	commissionID = strings.TrimSpace(commissionID)
	if commissionID == "" {
		return empty, fmt.Errorf("commission ID is required")
	}
	var result commissionResponse
	if err := r.post(ctx, getCommissionPath, map[string]string{"id": commissionID}, &result); err != nil {
		return empty, err
	}
	if result.Commission.ID != commissionID || result.Commission.State != "COMMISSION_STATE_LIVE" {
		return empty, fmt.Errorf("Research Desk GetCommission did not return the exact live commission")
	}
	if result.Review == nil {
		return domain.ManagedReviewSchedule{CommissionID: commissionID, Known: false, Reason: "retained supervision review projection is missing"}, nil
	}
	review := domain.ManagedReviewSchedule{CommissionID: commissionID, Known: result.Review.Deadline.Evidence.Known, Subjects: append([]string(nil), result.Review.Subjects...), Reason: result.Review.Deadline.Evidence.Reason}
	if result.Review.Deadline.Value != nil {
		if !review.Known {
			return empty, fmt.Errorf("Research Desk returned a deadline with unknown evidence")
		}
		review.Deadline = result.Review.Deadline.Value.UTC()
	}
	return review, nil
}

func (r *ReviewReader) post(ctx context.Context, path string, input, result any) error {
	if r == nil || r.ResolveURL == nil || r.Authorization == nil {
		return fmt.Errorf("Research Desk review reader is unavailable")
	}
	base, err := r.ResolveURL(ctx)
	if err != nil {
		return err
	}
	auth, err := r.Authorization(ctx)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(auth, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")) == "" {
		return fmt.Errorf("Research Desk review read requires the Agent Manager service credential")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", auth)
	request.Header.Set("Content-Type", "application/json")
	client := r.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Research Desk request returned HTTP %d", response.StatusCode)
	}
	decoder := json.NewDecoder(http.MaxBytesReader(nil, response.Body, 1<<20))
	if err := decoder.Decode(result); err != nil {
		return fmt.Errorf("decode Research Desk request: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("Research Desk request returned trailing JSON")
	}
	return nil
}

// VerifyHandoff checks the immutable packet and consumer against the Desk's current readings.
func (r *ReviewReader) VerifyHandoff(ctx context.Context, commission, packetSHA, contract string) error {
	var result struct {
		Ready bool `json:"ready"`
	}
	err := r.post(ctx, "/api/v1/research/managed-dispatch/handoff", map[string]string{
		"commission_id": commission, "packet_sha256": packetSHA, "contract_id": contract,
	}, &result)
	if err != nil {
		return err
	}
	if !result.Ready {
		return fmt.Errorf("Research Desk has not released %s", contract)
	}
	return nil
}
