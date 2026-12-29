package deployments

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// LPBSReleaseClient talks to landing-page-business-suite for release-time
// control-plane checks: upload readiness and post-publish verification.
// The same interface is wrapped by tests to inject fakes.
type LPBSReleaseClient interface {
	// CheckDeployReadiness calls POST /api/v1/deploy-readiness for the app.
	// A 200 response indicates LPBS is ready to accept a new release.
	CheckDeployReadiness(ctx context.Context, req *LPBSReadinessRequest) (*LPBSReadinessResult, error)

	// Verify calls GET /api/v1/updates/{app_key}/verify and reports whether
	// the expected version is live on the channel.
	Verify(ctx context.Context, req *LPBSVerifyRequest) (*LPBSVerifyResult, error)
}

type LPBSRecoveryRequest struct {
	RemoteProfile         string
	AppKey                string
	VariantKey            string
	ExpectedRevision      int64
	ExpectedPredecessor   int64
	Action                string
	DataCompatibility     string
	ArtifactIDs           map[string]int64
	CandidateID           string
	DestinationRevisionID string
	Halted                bool
	Reason                string
	Confirmation          string
	DryRun                bool
}

type LPBSRecoveryReceipt struct {
	AppKey                string    `json:"app_key"`
	VariantKey            string    `json:"variant_key"`
	Revision              int64     `json:"revision"`
	PredecessorRevision   int64     `json:"predecessor_revision"`
	Action                string    `json:"action"`
	Halted                bool      `json:"halted"`
	CandidateID           string    `json:"candidate_id,omitempty"`
	DestinationRevisionID string    `json:"destination_revision_id,omitempty"`
	Outcome               string    `json:"outcome"`
	Health                string    `json:"health"`
	ExternalReceipt       string    `json:"external_receipt"`
	ObservedAt            time.Time `json:"observed_at"`
	DryRun                bool      `json:"dry_run"`
}

type LPBSRecoveryClient interface {
	HaltChannel(context.Context, *LPBSRecoveryRequest) (*LPBSRecoveryReceipt, error)
}

type LPBSChannelRecoveryClient interface {
	RecoverChannel(context.Context, *LPBSRecoveryRequest) (*LPBSRecoveryReceipt, error)
}

// LPBSReadinessRequest is the body for the deploy-readiness check.
type LPBSReadinessRequest struct {
	AppKey        string `json:"app_key"`
	RemoteProfile string `json:"remote_profile,omitempty"`
	Channel       string `json:"channel,omitempty"`
	ProfileTag    string `json:"profile_tag,omitempty"`
}

// LPBSReadinessResult is the decoded deploy-readiness response.
type LPBSReadinessResult struct {
	Ready bool            `json:"ready"`
	Gates []ReadinessGate `json:"gates,omitempty"`
	Error string          `json:"error,omitempty"`
}

// ReadinessGate reports one gate's status within the readiness response.
type ReadinessGate struct {
	Name    string `json:"name"`
	Ready   bool   `json:"ready"`
	Message string `json:"message,omitempty"`
}

// LPBSVerifyRequest is the input for a post-release verify call.
type LPBSVerifyRequest struct {
	ExpectedWindowsPackageDigest string
	AppKey                       string
	Channel                      string
	Platform                     string
	ExpectedVersion              string
	ExpectedSHA512               string
	Deep                         bool
}

// LPBSVerifyResult mirrors LPBS /verify response.
type LPBSVerifyResult struct {
	WindowsPackageDigest string `json:"windows_package_digest,omitempty"`
	AppKey               string `json:"app_key"`
	Channel              string `json:"channel"`
	Platform             string `json:"platform"`
	ExpectedVersion      string `json:"expected_version"`
	ObservedVersion      string `json:"observed_version,omitempty"`
	ObservedSHA512       string `json:"observed_sha512,omitempty"`
	SHA512Match          bool   `json:"sha512_match"`
	Match                bool   `json:"match"`
	Error                string `json:"error,omitempty"`
}

// UnmarshalJSON accepts only the producer's canonical actual_* fields. The
// adapter translates those names into the deployment-manager domain's
// observed_* fields, while refusing a successful response that omits the
// producer's byte and version observations.
func (r *LPBSVerifyResult) UnmarshalJSON(data []byte) error {
	type wire struct {
		AppKey               string  `json:"app_key"`
		Channel              string  `json:"channel"`
		Platform             string  `json:"platform"`
		ExpectedVersion      string  `json:"expected_version"`
		WindowsPackageDigest string  `json:"windows_package_digest,omitempty"`
		ActualVersion        *string `json:"actual_version"`
		ActualSHA512         *string `json:"actual_sha512"`
		SHA512Match          *bool   `json:"sha512_match"`
		Match                bool    `json:"match"`
		Error                string  `json:"error,omitempty"`
	}
	var value wire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value.ActualVersion == nil || value.ActualSHA512 == nil || value.SHA512Match == nil {
		return fmt.Errorf("verify response is missing canonical actual_version, actual_sha512, or sha512_match")
	}
	r.AppKey, r.Channel, r.Platform = value.AppKey, value.Channel, value.Platform
	r.ExpectedVersion = value.ExpectedVersion
	r.WindowsPackageDigest = value.WindowsPackageDigest
	r.ObservedVersion = *value.ActualVersion
	r.ObservedSHA512 = *value.ActualSHA512
	r.SHA512Match = *value.SHA512Match
	r.Match, r.Error = value.Match, value.Error
	return nil
}
