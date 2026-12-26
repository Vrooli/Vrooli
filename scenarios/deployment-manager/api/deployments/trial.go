package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Trial is a channel observation, separate from a promotion. No device
// identifier crosses the delivery boundary.
type Trial struct {
	Candidate     *TrialCandidate `json:"candidate,omitempty"`
	Revision      int64           `json:"revision"`
	State         string          `json:"state"`
	ArtifactID    int64           `json:"artifact_id"`
	Version       string          `json:"version"`
	Admitted      int             `json:"admitted"`
	Opened        int             `json:"opened"`
	Failed        int             `json:"failed"`
	Limit         int             `json:"limit"`
	Reason        string          `json:"reason"`
	StopCause     string          `json:"stop_cause,omitempty"`
	StableVersion string          `json:"stable_version,omitempty"`
}

// TrialCandidate is the channel owner's assessment of a version number.
// Only the staged artifact and its matching review can authorize a release.
type TrialCandidate struct {
	Version  string `json:"version"`
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason"`
}

// CanStart binds the read to the exact channel snapshot including the
// stopped artifact when the operator wants to repair an existing group.
func (t Trial) CanStart(version string, revision, previous int64) bool {
	return t.Candidate != nil && t.Candidate.Eligible && t.Candidate.Version == version && version != "" &&
		revision > 0 && t.Revision == revision && t.ArtifactID == previous &&
		((t.State == "none" && previous == 0) || (t.State == "stopped" && previous > 0))
}

type TrialChange struct {
	AppKey        string `json:"app_key"`
	Variant       string `json:"variant_key"`
	Platform      string `json:"platform"`
	Revision      int64  `json:"expected_revision"`
	Action        string `json:"action"`
	ArtifactID    int64  `json:"artifact_id"`
	ExpectedID    int64  `json:"expected_trial_artifact_id"`
	Compatibility string `json:"data_compatibility"`
	Notes         string `json:"release_notes"`
	ReleaseID     string `json:"release_id"`
	Version       string `json:"version"`
	SHA512        string `json:"sha512"`
}

type TrialOwner interface {
	WebsiteTrial(context.Context, string, TrialChange) (Trial, error)
}

func (c *lazyLPBSReleaseClient) WebsiteTrial(ctx context.Context, profile string, q TrialChange) (Trial, error) {
	client, err := c.resolve()
	if err != nil {
		return Trial{}, err
	}
	return client.WebsiteTrial(ctx, profile, q)
}

func (c *HTTPLPBSReleaseClient) WebsiteTrial(ctx context.Context, profile string, q TrialChange) (Trial, error) {
	if profile == "" || !q.supported() {
		return Trial{}, errors.New("a connected Linux website is required")
	}
	var payload any
	path := "/admin/download-channels/trial"
	method := "GET"
	switch q.Action {
	case "":
		query := url.Values{"app_key": {q.AppKey}, "platform": {q.Platform}, "variant_key": {q.Variant}}
		if q.Version != "" {
			query.Set("candidate_version", q.Version)
		}
		path += "?" + query.Encode()
	case "start", "repair":
		if !q.validRelease() {
			return Trial{}, errors.New("trial requires a compatible staged release and the exact predecessor")
		}
		method, payload = "POST", q
	case "stop":
		if q.ExpectedID <= 0 || q.Revision <= 0 {
			return Trial{}, errors.New("select an active trial to stop")
		}
		method, payload = "POST", q
	default:
		return Trial{}, errors.New("unsupported trial action")
	}
	body, err := (ramp.WebsiteClient{Request: c.adminRequest}).ProxyRequest(ctx, profile, method, path, payload)
	if err != nil {
		return Trial{}, err
	}
	return trialReceipt(body, q)
}

func trialReceipt(body []byte, q TrialChange) (Trial, error) {
	var t Trial
	var envelope struct {
		Data *Trial `json:"data"`
	}
	invalid := errors.New("the website did not confirm the selected trial")
	if json.Unmarshal(body, &envelope) != nil {
		return Trial{}, invalid
	}
	if envelope.Data != nil {
		t = *envelope.Data
	} else if json.Unmarshal(body, &t) != nil {
		return Trial{}, invalid
	}
	if !t.validCounts() || !t.validState() || !t.confirms(q) {
		return Trial{}, invalid
	}
	return t, nil
}

func (q TrialChange) validRelease() bool {
	if q.Action == "start" && q.ExpectedID != 0 || q.Action == "repair" && q.ExpectedID <= 0 {
		return false
	}
	return q.Revision > 0 && q.ArtifactID > 0 && q.Version != "" && q.SHA512 != "" && q.ReleaseID != "" && q.Compatibility == "compatible"
}

func (t Trial) validCounts() bool {
	// Subtract only after checking both operands against the admission cap.
	return t.Limit == 10 && t.Admitted >= 0 && t.Admitted <= t.Limit &&
		t.Opened >= 0 && t.Opened <= t.Admitted && t.Failed >= 0 && t.Failed <= t.Admitted-t.Opened
}

func (t Trial) validState() bool {
	if t.State != "stopped" && (t.StopCause != "" || t.Reason != "") {
		return false
	}
	switch t.StopCause {
	case "", "owner":
	case "launch_failed", "launch_timeout":
		if t.Failed == 0 {
			return false
		}
	default:
		return false
	}
	if t.State == "none" {
		return t.ArtifactID == 0 && t.Version == "" && t.Admitted == 0
	}
	if t.ArtifactID <= 0 || t.Version == "" {
		return false
	}
	switch t.State {
	case "testing":
		return t.Failed == 0
	case "ready":
		return t.Opened > 0 && t.Opened == t.Admitted
	case "stopped":
		return true
	default:
		return false
	}
}

func (t Trial) confirms(q TrialChange) bool {
	if t.Revision <= 0 {
		return false
	}
	if q.Action == "" {
		return t.Candidate == nil || (q.Version != "" && t.Candidate.Version == q.Version && (!t.Candidate.Eligible || t.CanStart(q.Version, t.Revision, t.ArtifactID)))
	}
	if t.Revision != q.Revision {
		return false
	}
	switch q.Action {
	case "stop":
		return t.ArtifactID == q.ExpectedID && t.State == "stopped"
	case "start", "repair":
		return t.ArtifactID == q.ArtifactID && t.Version == q.Version && t.State == "testing"
	default:
		return false
	}
}
func (q TrialChange) supported() bool {
	return q.AppKey != "" && q.Platform == "linux" && q.Variant == "default"
}

// AllowsAudience requires an explicit decision against the observed revision
// before a successful trial can reach everyone.
func (t Trial) AllowsAudience(q ramp.ShopRequest) bool {
	if q.Audience == "first_ten" {
		return t.CanStart(q.Version, q.Predecessor, q.TrialArtifact)
	}
	if !t.validCounts() || !t.validState() || (q.Predecessor != 0 && q.Predecessor != t.Revision) {
		return false
	}
	if t.State == "none" {
		return q.Audience == "" || q.Audience == "everyone"
	}
	return t.State == "ready" && q.Audience == "everyone" && q.Predecessor > 0 && q.Version == t.Version
}
