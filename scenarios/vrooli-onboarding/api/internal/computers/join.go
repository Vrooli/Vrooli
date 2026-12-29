package computers

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/nodereach/pairingwords"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// JoinInvitation is one validated invitation. The receiving app never treats
// command text as input: every field is checked before Bridge is asked.
type JoinInvitation struct {
	ControlPlaneURL     string
	ControllerPublicKey string
	ReleaseVersion      string
	InstallBaseURL      string
	Profile             string
	Limit               string
	Scopes              []string
	Components          []string
	Target              string
	ExpiresAt           time.Time
}

// JoinReview is what this computer says before it asks Bridge for anything.
type JoinReview struct {
	Ready                 bool
	Reason                string
	Target                string
	ReleaseVersion        string
	AlreadyConnected      bool
	ControllerMatches     bool
	Components            []string
	ControllerFingerprint string
	ExpiresAt             time.Time
}

// JoinAttempt is one invitation request in progress.
type JoinAttempt struct {
	ID                  string
	RequestID           string
	Words               []string
	KeyFingerprint      string
	ExpiresAt           time.Time
	ControllerPublicKey string
	State               computersv1.JoinState
	NodeID              string
	Detail              string
	Connected           bool
}

// Joiner owns the local Bridge join operation. It uses the installed Bridge
// agent and its existing invitation/pin state, never a new identity.
type Joiner interface {
	Review(ctx context.Context, invitation *computersv1.JoinInvitation) (JoinReview, error)
	Start(ctx context.Context, invitation *computersv1.JoinInvitation) (JoinAttempt, error)
	Get(ctx context.Context, id string) (JoinAttempt, error)
	Cancel(ctx context.Context, id string) error
}

var requiredComponents = []string{"vrooli-cli", "vrooli-bridge-cli", "vrooli-bridge-agent"}

// NormalizeInvitation checks the non-secret details given by the issuing
// screen. It refuses incomplete, unbounded, expired or broader-than-inventory
// invitations instead of silently falling back.
func NormalizeInvitation(raw *computersv1.JoinInvitation, now time.Time) (JoinInvitation, error) {
	if raw == nil {
		return JoinInvitation{}, no(NotNow, "Paste the invitation details from the other computer first.")
	}
	endpoint, err := nodejoin.NormalizeControlPlaneURL(raw.GetControlPlaneUrl())
	if err != nil {
		return JoinInvitation{}, no(NotNow, "The invitation address is not valid. Check it on the other computer.")
	}
	controller := strings.TrimSpace(raw.GetControllerPublicKey())
	decoded, err := base64Decode(controller)
	if err != nil || len(decoded) != 32 || !canonicalKey(controller) {
		return JoinInvitation{}, no(NotNow, "The invitation does not include a valid controller identity. Ask for a new invitation.")
	}
	release := strings.TrimSpace(raw.GetReleaseVersion())
	if !nodejoin.FixedReleaseTag(release) {
		return JoinInvitation{}, no(NotNow, "The invitation does not name a fixed signed release. Ask for a new invitation.")
	}
	installBase := strings.TrimSpace(raw.GetInstallBaseUrl())
	profile := strings.TrimSpace(raw.GetProfile())
	limit := strings.TrimSpace(raw.GetLimit())
	resolved, err := nodejoin.Resolve(nodejoin.Request{
		ControlPlaneURL: endpoint, Profile: profile, Limit: limit,
		ReleaseVersion: release, InstallBaseURL: installBase,
	})
	if err != nil || resolved.Profile != "minimal" || resolved.Limit != "look-only" || resolved.ControlPlaneURL != endpoint ||
		resolved.ReleaseVersion != release || !strings.HasPrefix(resolved.InstallBaseURL, "https://") {
		return JoinInvitation{}, no(NotNow, "The invitation release or setup is not valid. Ask for a new invitation.")
	}
	if !nodejoin.IsInventory(raw.GetScopes()) {
		return JoinInvitation{}, no(NotNow, "This invitation is not limited to inventory access. Ask for a new invitation.")
	}
	components := slices.Clone(raw.GetComponents())
	for _, required := range requiredComponents {
		if !slices.Contains(components, required) {
			return JoinInvitation{}, no(NotNow, "The invitation is missing the components this computer needs. Ask for a new invitation.")
		}
	}
	target, err := nodejoin.ParseTarget(raw.GetTarget())
	if err != nil || strings.TrimSpace(raw.GetTarget()) == "" {
		return JoinInvitation{}, no(NotNow, "The invitation does not say which computer it is for. Ask for a new invitation.")
	}
	var expires time.Time
	if stamp := raw.GetExpiresAt(); stamp != nil {
		expires = stamp.AsTime()
		if !now.Before(expires) {
			return JoinInvitation{}, no(NotNow, "This invitation has expired. Ask for a new invitation.")
		}
	}
	return JoinInvitation{
		ControlPlaneURL: endpoint, ControllerPublicKey: controller, ReleaseVersion: release,
		InstallBaseURL: resolved.InstallBaseURL, Profile: resolved.Profile, Limit: resolved.Limit,
		Scopes: slices.Clone(raw.GetScopes()), Components: components, Target: string(target), ExpiresAt: expires,
	}, nil
}

// CheckLocal checks the invitation against this computer before Bridge sees it.
func (inv JoinInvitation) CheckLocal(now time.Time, goos, localRelease string) error {
	if !inv.ExpiresAt.IsZero() && !now.Before(inv.ExpiresAt) {
		return no(NotNow, "This invitation has expired. Ask for a new invitation.")
	}
	if inv.Target == "windows" && goos != "windows" {
		return no(NotNow, "This invitation is for a Windows computer. Open it on that computer or ask for a new invitation.")
	}
	if inv.Target == "unix" && goos == "windows" {
		return no(NotNow, "This invitation is for a Mac or Linux computer. Open it on that computer or ask for a new invitation.")
	}
	if strings.TrimSpace(localRelease) == "" {
		return no(NotNow, "This computer is not running the signed release named in the invitation. Install that release first.")
	}
	if strings.TrimSpace(localRelease) != inv.ReleaseVersion {
		return no(NotNow, fmt.Sprintf("This invitation is for Vrooli %s, but this computer has %s.", inv.ReleaseVersion, localRelease))
	}
	return nil
}

func base64Decode(raw string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
}

func canonicalKey(raw string) bool {
	decoded, err := base64Decode(raw)
	return err == nil && len(decoded) == 32 && base64.StdEncoding.EncodeToString(decoded) == strings.TrimSpace(raw)
}

// Fingerprint is the short public label shown beside the words.
func (inv JoinInvitation) Fingerprint() string {
	return pairingwords.Fingerprint(inv.ControllerPublicKey)
}

// ReviewJoin checks an invitation against this computer without enrolling.
func (s *Service) ReviewJoin(ctx context.Context, invitation *computersv1.JoinInvitation) (*computersv1.ReviewJoinResponse, error) {
	if s.Join == nil {
		return nil, no(NotPossible, "Joining from an invitation is not available here.")
	}
	review, err := s.Join.Review(ctx, invitation)
	if err != nil {
		return nil, err
	}
	answer := &computersv1.ReviewJoinResponse{
		Ready: review.Ready, Reason: review.Reason, Target: review.Target, ReleaseVersion: review.ReleaseVersion,
		AlreadyConnected: review.AlreadyConnected, ControllerMatches: review.ControllerMatches,
		Components: slices.Clone(review.Components), ControllerFingerprint: review.ControllerFingerprint,
	}
	if !review.ExpiresAt.IsZero() {
		answer.ExpiresAt = timestamppb.New(review.ExpiresAt)
	}
	return answer, nil
}

// StartJoin begins one explicit invitation request with the local Bridge agent.
func (s *Service) StartJoin(ctx context.Context, invitation *computersv1.JoinInvitation) (*computersv1.StartJoinResponse, error) {
	if s.Join == nil {
		return nil, no(NotPossible, "Joining from an invitation is not available here.")
	}
	attempt, err := s.Join.Start(ctx, invitation)
	if err != nil {
		return nil, err
	}
	answer := &computersv1.StartJoinResponse{
		JoinId: attempt.ID, RequestId: attempt.RequestID, Words: slices.Clone(attempt.Words),
		KeyFingerprint: attempt.KeyFingerprint, ControllerPublicKey: attempt.ControllerPublicKey, State: attempt.State,
	}
	if !attempt.ExpiresAt.IsZero() {
		answer.ExpiresAt = timestamppb.New(attempt.ExpiresAt)
	}
	return answer, nil
}

// GetJoin follows one invitation request.
func (s *Service) GetJoin(ctx context.Context, id string) (*computersv1.GetJoinResponse, error) {
	if s.Join == nil {
		return nil, no(NotPossible, "Joining from an invitation is not available here.")
	}
	if strings.TrimSpace(id) == "" {
		return nil, no(NotFound, "There is no such join.")
	}
	attempt, err := s.Join.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	answer := &computersv1.GetJoinResponse{
		JoinId: attempt.ID, State: attempt.State, NodeId: attempt.NodeID, Detail: attempt.Detail,
		Connected: attempt.Connected, Words: slices.Clone(attempt.Words), KeyFingerprint: attempt.KeyFingerprint,
	}
	if !attempt.ExpiresAt.IsZero() {
		answer.ExpiresAt = timestamppb.New(attempt.ExpiresAt)
	}
	return answer, nil
}

// CancelJoin stops one invitation request before approval.
func (s *Service) CancelJoin(ctx context.Context, id string) error {
	if s.Join == nil {
		return no(NotPossible, "Joining from an invitation is not available here.")
	}
	if strings.TrimSpace(id) == "" {
		return no(NotFound, "There is no such join.")
	}
	return s.Join.Cancel(ctx, id)
}
