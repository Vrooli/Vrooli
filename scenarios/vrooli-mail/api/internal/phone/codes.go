package phone

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

const (
	// PhoneCodeReaderPrincipal and PhoneCodeReaderScope identify the built-in
	// Secrets Manager listener for phone-delivered codes. It can read only
	// recent verification codes, never full messages, and only while the
	// owner's code permission is active.
	PhoneCodeReaderPrincipal = "secrets-manager-phone-code-reader"
	PhoneCodeReaderScope     = "vrooli-mail:phone-verification-code.read"

	// PhoneReadScope is the account-scoped read capability an owner-agent
	// caller must hold before a phone code can be read on its behalf.
	PhoneReadScope = "vrooli-mail:phone.read"

	phoneCodeDefaultLookback = 15 * time.Minute
	phoneCodeMaxLookback     = 24 * time.Hour
	phoneCodeWaitLimit       = 60 * time.Second
	phoneCodeScanMessages    = 25
)

// A code is 4-8 digits, anchored by a nearby code keyword. Many codes arrive
// from 5-6 digit short codes, so matching is on content, never on sender.
var phoneCodePattern = regexp.MustCompile(`\b[0-9]{4,8}\b`)
var phoneCodeKeyword = regexp.MustCompile(`(?i)code|verif|confirm|sign[- ]?in|login|one[- ]time|otp|passcode|security|pin\b`)
var phoneNonCodeCue = regexp.MustCompile(`(?i)\b(statement|invoice|receipt|order|balance|account|card|amount|total|tracking)\b`)

var (
	ErrPhoneCodeDenied  = errors.New("phone verification code denied")
	ErrPhoneCodeInvalid = errors.New("invalid phone verification code request")
)

// PhoneCodePolicy answers whether the installation currently permits reading
// verification codes. A nil policy denies.
type PhoneCodePolicy interface {
	ReadPhoneCodes(context.Context) (bool, error)
}

// PhoneCodePolicyFunc adapts a function to PhoneCodePolicy.
type PhoneCodePolicyFunc func(context.Context) (bool, error)

func (f PhoneCodePolicyFunc) ReadPhoneCodes(ctx context.Context) (bool, error) { return f(ctx) }

// RecentReader answers bounded recent reads over captured messages.
type RecentReader interface {
	Recent(ctx context.Context, accountID string, sinceUnixMS int64, limit int) ([]Message, error)
}

// AccountLookup proves the account exists so a denied read never discloses it.
type AccountLookup interface {
	Get(context.Context, string) (Account, error)
}

// PhoneVerificationCode is a bounded recent-message code match. No full body
// is returned; callers receive only the code and message envelope metadata.
// The code is ephemeral and is never persisted by this service.
type PhoneVerificationCode struct {
	Found       bool
	AccountID   string
	MessageID   string
	Code        string
	Sender      string
	ReceivedAt  int64
	SearchScope string
}

// PhoneCodeService extracts a verification code from recent captured phone
// messages. It mirrors mailbox.VerificationCodeService: a narrow principal, a
// bounded wait, keyword-anchored extraction, and no persisted code.
type PhoneCodeService struct {
	Messages RecentReader
	Accounts AccountLookup
	Allow    PhoneCodePolicy
	Now      func() time.Time
}

func (s PhoneCodeService) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// authorize returns a recheck closure that must still hold when a match is
// returned, so a permission revoked mid-wait cannot leak a code.
func (s PhoneCodeService) authorize(ctx context.Context, account string) (func() bool, error) {
	if s.Messages == nil || s.Accounts == nil || s.Allow == nil || strings.TrimSpace(account) == "" || len(account) > 128 {
		return nil, ErrPhoneCodeDenied
	}
	now := s.now()
	if p, err := authn.RequireCapability(ctx, PhoneCodeReaderScope); err == nil &&
		p.IsVerified() && p.Kind == identity.ActorService && p.Source == identity.SourceScenarioAuthenticator &&
		p.Subject == PhoneCodeReaderPrincipal && (p.ExpiresAt.IsZero() || now.Before(p.ExpiresAt)) {
		if !s.accountExists(ctx, account) || !s.allowed(ctx) {
			return nil, ErrPhoneCodeDenied
		}
		return func() bool { return s.allowed(ctx) && s.accountExists(ctx, account) }, nil
	}
	p, err := accounts.RequireAccountActor(ctx, PhoneReadScope, "phone.verification_code.read", account, now)
	if err != nil {
		return nil, ErrPhoneCodeDenied
	}
	if !s.accountExists(ctx, account) || !s.allowed(ctx) {
		return nil, ErrPhoneCodeDenied
	}
	return func() bool {
		if !p.ExpiresAt.IsZero() && !s.now().Before(p.ExpiresAt) {
			return false
		}
		return s.allowed(ctx) && s.accountExists(ctx, account)
	}, nil
}

func (s PhoneCodeService) allowed(ctx context.Context) bool {
	ok, err := s.Allow.ReadPhoneCodes(ctx)
	return err == nil && ok
}

func (s PhoneCodeService) accountExists(ctx context.Context, account string) bool {
	if _, err := s.Accounts.Get(ctx, account); err != nil {
		return false
	}
	return true
}

// Wait scans recent captured messages at least once and, while timeoutSeconds
// is set, polls a bounded window for a newly captured matching message.
func (s PhoneCodeService) Wait(ctx context.Context, account, senderQuery, purpose string, sinceUnix int64, timeoutSeconds int, excludeCode string) (PhoneVerificationCode, error) {
	if strings.TrimSpace(account) == "" || len(account) > 128 || len(senderQuery) > 256 || len(purpose) > 256 || len(excludeCode) > 64 {
		return PhoneVerificationCode{}, ErrPhoneCodeInvalid
	}
	recheck, err := s.authorize(ctx, account)
	if err != nil {
		return PhoneVerificationCode{}, err
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout < 0 {
		return PhoneVerificationCode{}, ErrPhoneCodeInvalid
	}
	if timeout > phoneCodeWaitLimit {
		timeout = phoneCodeWaitLimit
	}
	deadline := s.now().Add(timeout)
	for {
		match, found, err := s.scan(ctx, account, senderQuery, purpose, sinceUnix, excludeCode)
		if err != nil {
			return PhoneVerificationCode{}, err
		}
		if !recheck() {
			return PhoneVerificationCode{}, ErrPhoneCodeDenied
		}
		if found {
			match.Found, match.SearchScope = true, "captured_recent"
			return match, nil
		}
		if timeout == 0 || !s.now().Before(deadline) {
			if ctx.Err() != nil {
				return PhoneVerificationCode{}, ErrPhoneCodeDenied
			}
			return PhoneVerificationCode{Found: false, AccountID: account, SearchScope: "captured_recent"}, nil
		}
		select {
		case <-ctx.Done():
			return PhoneVerificationCode{}, ErrPhoneCodeDenied
		case <-time.After(2 * time.Second):
		}
	}
}

func (s PhoneCodeService) scan(ctx context.Context, account, senderQuery, purpose string, sinceUnix int64, excludeCode string) (PhoneVerificationCode, bool, error) {
	now := s.now()
	since := now.Add(-phoneCodeDefaultLookback)
	if sinceUnix > 0 {
		requested := time.Unix(sinceUnix, 0)
		if requested.After(since) {
			since = requested
		}
	}
	if earliest := now.Add(-phoneCodeMaxLookback); since.Before(earliest) {
		since = earliest
	}
	items, err := s.Messages.Recent(ctx, account, since.UnixMilli(), phoneCodeScanMessages)
	if err != nil {
		return PhoneVerificationCode{}, false, ErrPhoneCodeDenied
	}
	for _, item := range items {
		if match, ok := matchPhoneCode(item, senderQuery, purpose, excludeCode); ok {
			return match, true, nil
		}
	}
	return PhoneVerificationCode{}, false, nil
}

func matchPhoneCode(item Message, senderQuery, purpose, excludeCode string) (PhoneVerificationCode, bool) {
	if senderQuery != "" && !strings.Contains(strings.ToLower(item.Sender), strings.ToLower(senderQuery)) {
		return PhoneVerificationCode{}, false
	}
	if purpose != "" && !strings.Contains(strings.ToLower(item.Body), strings.ToLower(purpose)) {
		return PhoneVerificationCode{}, false
	}
	code := extractPhoneCode(item.Body, excludeCode)
	if code == "" {
		return PhoneVerificationCode{}, false
	}
	return PhoneVerificationCode{
		AccountID: item.AccountID, MessageID: item.MessageID,
		Code: code, Sender: item.Sender, ReceivedAt: item.ReceivedUnixMS / 1000,
	}, true
}

// extractPhoneCode finds the best 4-8 digit run near a code keyword. It
// prefers a 6-digit group, a keyword-adjacent group, and one near the start of
// the message, and it refuses a bare number in a non-code document.
func extractPhoneCode(text, exclude string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) > 4096 {
		trimmed = trimmed[:4096]
	}
	locs := phoneCodePattern.FindAllStringIndex(trimmed, -1)
	hasKeyword := phoneCodeKeyword.MatchString(trimmed)
	nonCode := phoneNonCodeCue.MatchString(trimmed) && !phoneCodeKeyword.MatchString(trimmed)
	best, bestScore := "", 0
	for _, loc := range locs {
		raw := trimmed[loc[0]:loc[1]]
		if raw == strings.TrimSpace(exclude) {
			continue
		}
		start := loc[0] - 48
		if start < 0 {
			start = 0
		}
		end := loc[1] + 48
		if end > len(trimmed) {
			end = len(trimmed)
		}
		nearKeyword := phoneCodeKeyword.MatchString(trimmed[start:end])
		if !nearKeyword && !hasKeyword {
			continue
		}
		if nonCode && !nearKeyword {
			continue
		}
		score := 0
		if len(raw) == 6 {
			score += 30
		} else {
			score += 10
		}
		if nearKeyword {
			score += 25
		}
		if loc[0] <= 120 {
			score += 10
		}
		if score > bestScore {
			best, bestScore = raw, score
		}
	}
	if bestScore < 45 {
		return ""
	}
	return best
}

// redactCodes masks every 4-8 digit run so a reader can print a message
// preview without exposing a verification code.
func redactCodes(text string) string {
	return phoneCodePattern.ReplaceAllStringFunc(text, func(m string) string {
		return strings.Repeat("*", len(m))
	})
}
