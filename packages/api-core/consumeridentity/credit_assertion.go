package consumeridentity

import (
	"errors"
	"strings"
	"time"
)

const (
	CreditAssertionVersion                = 1
	CreditAdmissionScope                  = "credits:admit"
	CreditGatewayAudience                 = "scenario:ai-gateway"
	CreditAssertionSource                 = CreditAssertionSourceAIDoor
	CreditAssertionSourceAIDoor           = "lpbs-aidoor"
	CreditAssertionSourceMeteredInference = "lpbs-metered-inference"
	CreditAssertionSourceAgentManagerRun  = "lpbs-agent-manager-run"
)

var ErrCreditAssertionMismatch = errors.New("credit assertion scope mismatch")

type CreditAssertionExpectation struct {
	BusinessAccountID string
	ActorID           string
	AppKey            string
	FeatureID         string
	MaxCredits        int64
	MaxCostMicros     int64
	Audience          string
	OperationID       string
	Source            string
}

type CreditAssertionOwnerBinding struct {
	AppKey      string
	FeatureID   string
	OperationID string
	Source      string
}

func (s *Signer) SignCreditAssertion(expect CreditAssertionExpectation, ttl time.Duration) (string, time.Time, error) {
	if expect.Source == CreditAssertionSourceAgentManagerRun {
		return "", time.Time{}, errors.New("Agent Manager run credits require the session-bound run assertion signer")
	}
	if err := validateCreditAssertion(expect); err != nil {
		return "", time.Time{}, err
	}
	return s.SignWithTTL(Claims{
		Subject: expect.ActorID,
		UserID:  expect.ActorID,
		Credit: &CreditAssertion{
			Version: CreditAssertionVersion, BusinessAccountID: expect.BusinessAccountID,
			ActorID: expect.ActorID, AppKey: expect.AppKey, FeatureID: expect.FeatureID, MaxCredits: expect.MaxCredits,
			MaxCostMicros: expect.MaxCostMicros, Audience: expect.Audience,
			OperationID: expect.OperationID, Source: expect.Source, Scopes: []string{CreditAdmissionScope},
		},
	}, ttl)
}

// SignAgentManagerRunCreditAssertion issues the complete short-lived LPBS
// bearer used by one admitted Agent Manager Gateway Run. The bearer also
// carries the active LPBS session claims so LPBS can recheck session expiry
// and revocation at dispatch. Account/actor resolution remains the caller's
// responsibility at the LPBS owner boundary.
func (s *Signer) SignAgentManagerRunCreditAssertion(expect CreditAssertionExpectation, binding AgentManagerRunCreditBinding, email, sessionID string, authTime time.Time, ttl time.Duration) (string, time.Time, error) {
	if expect.Source != CreditAssertionSourceAgentManagerRun || strings.TrimSpace(email) == "" || !isUUID(sessionID) || strings.TrimSpace(binding.BillingFeatureID) == "" ||
		expect.MaxCostMicros <= 0 || strings.TrimSpace(binding.RunID) == "" || strings.TrimSpace(binding.AuthorizationID) == "" || !isLowerHexDigest(binding.RequestFingerprint) {
		return "", time.Time{}, errors.New("complete Agent Manager run credit binding and active LPBS session are required")
	}
	if err := validateCreditAssertion(expect); err != nil {
		return "", time.Time{}, err
	}
	if !strings.HasPrefix(expect.FeatureID, "ai-gateway.run/") || strings.TrimPrefix(expect.FeatureID, "ai-gateway.run/") == "" {
		return "", time.Time{}, errors.New("Agent Manager run credit assertion requires an exact Gateway Run feature")
	}
	if !isUUID(binding.RunID) || !isUUID(binding.AuthorizationID) || !isUUID(expect.OperationID) {
		return "", time.Time{}, errors.New("Agent Manager run, authorization, and operation IDs must be UUIDs")
	}
	claims := Claims{
		Subject: expect.ActorID, UserID: expect.ActorID, Email: strings.TrimSpace(email), SessionID: strings.TrimSpace(sessionID),
		Credit: &CreditAssertion{
			Version: CreditAssertionVersion, BusinessAccountID: expect.BusinessAccountID,
			ActorID: expect.ActorID, AppKey: expect.AppKey, FeatureID: expect.FeatureID, MaxCredits: expect.MaxCredits,
			MaxCostMicros: expect.MaxCostMicros, Audience: expect.Audience,
			OperationID: expect.OperationID, Source: expect.Source, Scopes: []string{CreditAdmissionScope},
			AgentManagerRun: &binding,
		},
	}
	if !authTime.IsZero() {
		claims.AuthTime = authTime.Unix()
	}
	return s.SignWithTTL(claims, ttl)
}

// ValidateAgentManagerRunCreditAssertionClaims proves the signed one-operation
// grant still matches the caller's policy resolution and exact LPBS session.
func ValidateAgentManagerRunCreditAssertionClaims(claims Claims, expect CreditAssertionExpectation, binding AgentManagerRunCreditBinding, sessionID string) error {
	if expect.Source != CreditAssertionSourceAgentManagerRun || expect.MaxCostMicros <= 0 || validateCreditAssertion(expect) != nil ||
		!isUUID(binding.RunID) || !isUUID(binding.AuthorizationID) || !isUUID(expect.OperationID) || !isUUID(sessionID) || !isLowerHexDigest(binding.RequestFingerprint) || strings.TrimSpace(binding.BillingFeatureID) == "" ||
		claims.Subject != expect.ActorID || claims.UserID != expect.ActorID || strings.TrimSpace(sessionID) == "" || claims.SessionID != sessionID {
		return ErrCreditAssertionMismatch
	}
	if err := ValidateCreditAssertionClaims(claims, expect); err != nil {
		return err
	}
	a := claims.Credit
	if a.AgentManagerRun == nil || a.AgentManagerRun.RunID != binding.RunID || a.AgentManagerRun.AuthorizationID != binding.AuthorizationID || a.AgentManagerRun.RequestFingerprint != binding.RequestFingerprint {
		return ErrCreditAssertionMismatch
	}
	return nil
}

func VerifyCreditAssertion(verifier Verifier, token string, expect CreditAssertionExpectation) (Claims, error) {
	if err := validateCreditAssertion(expect); err != nil {
		return Claims{}, err
	}
	claims, err := verifier.Verify(token)
	if err != nil {
		return Claims{}, err
	}
	if err := ValidateCreditAssertionClaims(claims, expect); err != nil {
		return Claims{}, err
	}
	return claims, nil
}

func ValidateCreditAssertionClaims(claims Claims, expect CreditAssertionExpectation) error {
	if err := validateCreditAssertion(expect); err != nil {
		return err
	}
	a := claims.Credit
	if a == nil || a.Version != CreditAssertionVersion || a.BusinessAccountID != expect.BusinessAccountID ||
		a.ActorID != expect.ActorID || claims.Subject != expect.ActorID || a.AppKey != expect.AppKey || a.FeatureID != expect.FeatureID || a.MaxCredits != expect.MaxCredits ||
		a.MaxCostMicros != expect.MaxCostMicros || a.Audience != expect.Audience || a.OperationID != expect.OperationID || a.Source != expect.Source ||
		!hasExactCreditAdmissionScope(a.Scopes) {
		return ErrCreditAssertionMismatch
	}
	if expect.Source == CreditAssertionSourceAgentManagerRun {
		if a.AgentManagerRun == nil || !isUUID(a.AgentManagerRun.RunID) || !isUUID(a.AgentManagerRun.AuthorizationID) || !isLowerHexDigest(a.AgentManagerRun.RequestFingerprint) || strings.TrimSpace(a.AgentManagerRun.BillingFeatureID) == "" {
			return ErrCreditAssertionMismatch
		}
	} else if a.AgentManagerRun != nil {
		return ErrCreditAssertionMismatch
	}
	return nil
}

// ValidateCreditAssertionOwnerClaims verifies a signed token against its
// scenario-declared app/feature owner and the request's exact operation. The
// account, actor, and cap are taken from the already signature-verified claim.
func ValidateCreditAssertionOwnerClaims(claims Claims, binding CreditAssertionOwnerBinding) error {
	a := claims.Credit
	if a == nil || a.AppKey != binding.AppKey || a.FeatureID != binding.FeatureID || a.OperationID != binding.OperationID || a.Source != binding.Source {
		return ErrCreditAssertionMismatch
	}
	return ValidateCreditAssertionClaims(claims, CreditAssertionExpectation{
		BusinessAccountID: a.BusinessAccountID, ActorID: a.ActorID, AppKey: binding.AppKey,
		FeatureID: binding.FeatureID, MaxCredits: a.MaxCredits, MaxCostMicros: a.MaxCostMicros, Audience: CreditGatewayAudience,
		OperationID: binding.OperationID, Source: binding.Source,
	})
}

func validateCreditAssertion(expect CreditAssertionExpectation) error {
	if strings.TrimSpace(expect.BusinessAccountID) == "" || strings.TrimSpace(expect.ActorID) == "" ||
		strings.TrimSpace(expect.AppKey) == "" || strings.TrimSpace(expect.FeatureID) == "" || expect.MaxCredits <= 0 || expect.Audience != CreditGatewayAudience ||
		expect.MaxCostMicros < 0 || strings.TrimSpace(expect.OperationID) == "" || !knownCreditAssertionSource(expect.Source) {
		return errors.New("complete LPBS credit assertion binding is required")
	}
	return nil
}

func knownCreditAssertionSource(source string) bool {
	switch source {
	case CreditAssertionSourceAIDoor, CreditAssertionSourceMeteredInference, CreditAssertionSourceAgentManagerRun:
		return true
	default:
		return false
	}
}

func isUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' ||
		!(value[14] >= '1' && value[14] <= '8') || !(value[19] == '8' || value[19] == '9' || value[19] == 'a' || value[19] == 'b') {
		return false
	}
	for i, ch := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func isLowerHexDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, ch := range value {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func hasExactCreditAdmissionScope(scopes []string) bool {
	return len(scopes) == 1 && scopes[0] == CreditAdmissionScope
}
