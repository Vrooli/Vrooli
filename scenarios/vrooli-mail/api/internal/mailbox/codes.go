package mailbox

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailtext"
)

const (
	// CodeReaderPrincipal and CodeReaderScope identify the built-in Secrets
	// Manager listener. It can read only recent verification codes, never full
	// messages, and only while the owner's code permission is active.
	CodeReaderPrincipal = "secrets-manager-mail-code-reader"
	CodeReaderScope     = "vrooli-mail:verification-code.read"

	codeDefaultLookback = 15 * time.Minute
	codeMaxLookback     = 24 * time.Hour
	codeWaitLimit       = 60 * time.Second
	codeScanMessages    = 25
)

var codePattern = regexp.MustCompile(`\b(?:G-)?[0-9]{6,8}\b`)
var codeKeyword = regexp.MustCompile(`(?i)code|verif|confirm|sign[- ]?in|login|one[- ]time|otp|passcode|security`)

// CodeGrant extends read grants with the separate verification-code policy.
type CodeGrant interface {
	CanReadCodes(context.Context, identity.Principal, string) (bool, error)
}

// CodePolicy supplies the installation policy for the trusted listener.
type CodePolicy interface {
	Read(context.Context) (bool, error)
}

type CodePolicyFunc func(context.Context) (bool, error)

func (f CodePolicyFunc) Read(ctx context.Context) (bool, error) { return f(ctx) }

// VerificationCode is a bounded recent-mail code match. No MIME payload is
// returned; callers receive only the code and message envelope metadata.
type VerificationCode struct {
	Found       bool
	AccountID   string
	MessageID   string
	ThreadID    string
	Code        string
	Sender      string
	Subject     string
	ReceivedAt  int64
	SearchScope string
}

type VerificationCodeService struct {
	DB     MessageDB
	Grants ReadGrant
	Allow  CodePolicyFunc
	Now    func() time.Time
}

type codeRequest struct {
	AccountID      string
	SenderQuery    string
	Purpose        string
	SinceUnix      int64
	TimeoutSeconds int
	ExcludeCode    string
}

func (s VerificationCodeService) authorize(ctx context.Context, account string) (func() bool, error) {
	if s.DB == nil || s.Grants == nil || s.Now == nil || !valid(account, 128) {
		return nil, ErrMessageDenied
	}
	now := s.Now()
	if p, err := authn.RequireCapability(ctx, CodeReaderScope); err == nil &&
		p.IsVerified() && p.Kind == identity.ActorService && p.Source == identity.SourceScenarioAuthenticator &&
		p.Subject == CodeReaderPrincipal && (p.ExpiresAt.IsZero() || now.Before(p.ExpiresAt)) {
		if s.Allow == nil {
			return nil, ErrMessageDenied
		}
		allowed, err := s.Allow.Read(ctx)
		if err != nil || !allowed {
			return nil, ErrMessageDenied
		}
		var found int
		if err = s.DB.QueryRowContext(ctx, `SELECT 1 FROM mail_accounts WHERE id=?`, account).Scan(&found); err != nil || found != 1 {
			return nil, ErrMessageDenied
		}
		return func() bool {
			if s.Now().IsZero() {
				return false
			}
			if allowed, err := s.Allow.Read(ctx); err != nil || !allowed {
				return false
			}
			var ok int
			return s.DB.QueryRowContext(ctx, `SELECT 1 FROM mail_accounts WHERE id=?`, account).Scan(&ok) == nil && ok == 1
		}, nil
	}
	p, err := accounts.RequireAccountActor(ctx, "vrooli-mail:read", "mail.verification_code.read", account, now)
	if err != nil {
		return nil, ErrMessageDenied
	}
	codeGrants, ok := s.Grants.(CodeGrant)
	if !ok {
		return nil, ErrMessageDenied
	}
	allowed, err := codeGrants.CanReadCodes(ctx, p, account)
	if err != nil || !allowed {
		return nil, ErrMessageDenied
	}
	return func() bool {
		if !p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt) {
			return false
		}
		ok, err := codeGrants.CanReadCodes(ctx, p, account)
		return err == nil && ok
	}, nil
}

// Wait scans recent captured mail at least once, and while timeout_seconds is
// set polls a bounded window for a newly captured matching message.
func (s VerificationCodeService) Wait(ctx context.Context, account string, senderQuery, purpose string, sinceUnix int64, timeoutSeconds int, excludeCode string) (VerificationCode, error) {
	if s.DB == nil || s.Grants == nil || s.Now == nil || !valid(account, 128) || len(senderQuery) > 256 || len(purpose) > 256 || len(excludeCode) > 64 {
		return VerificationCode{}, ErrInvalid
	}
	recheck, err := s.authorize(ctx, account)
	if err != nil {
		return VerificationCode{}, err
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout < 0 {
		return VerificationCode{}, ErrInvalid
	}
	if timeout > codeWaitLimit {
		timeout = codeWaitLimit
	}
	deadline := s.Now().Add(timeout)
	for {
		req := codeRequest{AccountID: account, SenderQuery: senderQuery, Purpose: purpose, SinceUnix: sinceUnix, ExcludeCode: excludeCode}
		match, found, err := s.scan(ctx, req)
		if err != nil {
			return VerificationCode{}, err
		}
		if !recheck() {
			return VerificationCode{}, ErrMessageDenied
		}
		if found {
			match.Found, match.SearchScope = true, "captured_recent"
			return match, nil
		}
		if timeout == 0 || !s.Now().Before(deadline) || ctx.Err() != nil {
			if ctx.Err() != nil {
				return VerificationCode{}, ErrMessageDenied
			}
			return VerificationCode{Found: false, AccountID: account, SearchScope: "captured_recent"}, nil
		}
		select {
		case <-ctx.Done():
			return VerificationCode{}, ErrMessageDenied
		case <-time.After(2 * time.Second):
		}
	}
}

func (s VerificationCodeService) scan(ctx context.Context, req codeRequest) (VerificationCode, bool, error) {
	now := s.Now()
	since := now.Add(-codeDefaultLookback)
	if req.SinceUnix > 0 {
		requested := time.Unix(req.SinceUnix, 0)
		if requested.After(since) {
			since = requested
		}
	}
	if earliest := now.Add(-codeMaxLookback); since.Before(earliest) {
		since = earliest
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT provider_message_id,provider_thread_id,payload_json,captured_unix_ms FROM mail_captured_messages WHERE account_id=? AND captured_unix_ms>=? ORDER BY captured_unix_ms DESC,provider_message_id ASC LIMIT ?`, req.AccountID, since.UnixMilli(), codeScanMessages)
	if err != nil {
		return VerificationCode{}, false, ErrMessageDenied
	}
	defer rows.Close()
	for rows.Next() {
		var id, thread string
		var data []byte
		var captured int64
		if err = rows.Scan(&id, &thread, &data, &captured); err != nil {
			return VerificationCode{}, false, ErrMessageDenied
		}
		item, err := decodeCaptured(req.AccountID, id, thread, data, captured)
		if err != nil {
			continue
		}
		if match, ok := matchVerificationCode(item, req); ok {
			return match, true, nil
		}
	}
	if rows.Err() != nil {
		return VerificationCode{}, false, ErrMessageDenied
	}
	return VerificationCode{}, false, nil
}

func matchVerificationCode(item CapturedMessage, req codeRequest) (VerificationCode, bool) {
	subject, sender, snippet := messageHeaders(item.Message)
	if req.SenderQuery != "" && !strings.Contains(strings.ToLower(sender+" "+messageAddresses(item.Message)), strings.ToLower(req.SenderQuery)) {
		return VerificationCode{}, false
	}
	plain, _ := PlainText(item.Message.Payload)
	if plain == "" {
		plain, _ = HTMLTextFallback(item.Message.Payload)
	}
	haystack := strings.Join([]string{subject, sender, snippet, plain}, "\n")
	if req.Purpose != "" && !strings.Contains(strings.ToLower(haystack), strings.ToLower(req.Purpose)) {
		return VerificationCode{}, false
	}
	code := extractCodeFromParts(haystack, subject+"\n"+snippet, req.ExcludeCode)
	if code == "" {
		return VerificationCode{}, false
	}
	received := item.CapturedUnixMS / 1000
	if raw := strings.TrimSpace(item.Message.InternalDate); raw != "" {
		if ms, err := strconv.ParseInt(raw, 10, 64); err == nil && ms > 0 {
			received = ms / 1000
		}
	}
	return VerificationCode{
		AccountID: item.AccountID, MessageID: item.Message.ID, ThreadID: item.Message.ThreadID,
		Code: code, Sender: sender, Subject: subject, ReceivedAt: received,
	}, true
}

func messageHeaders(m gmail.Message) (subject, sender, snippet string) {
	snippet = m.Snippet
	if m.Payload == nil {
		return "", "", snippet
	}
	for _, h := range m.Payload.Headers {
		switch {
		case strings.EqualFold(h.Name, "subject") && subject == "":
			subject = displayValue(h.Value)
		case strings.EqualFold(h.Name, "from") && sender == "":
			sender = displayValue(h.Value)
		}
	}
	return subject, sender, snippet
}

func messageAddresses(m gmail.Message) string {
	if m.Payload == nil {
		return ""
	}
	var out []string
	for _, h := range m.Payload.Headers {
		if strings.EqualFold(h.Name, "from") || strings.EqualFold(h.Name, "to") || strings.EqualFold(h.Name, "delivered-to") {
			out = append(out, h.Value)
		}
	}
	return strings.Join(out, " ")
}

func displayValue(value string) string {
	if decoded, ok := mailtext.DecodeHeader(value); ok {
		return decoded
	}
	return value
}

func extractCode(text, exclude string) string {
	return extractCodeFromParts(text, "", exclude)
}

func extractCodeFromParts(text, headerContext, exclude string) string {
	locs := codePattern.FindAllStringIndex(text, -1)
	headerHasKeyword := codeKeyword.MatchString(headerContext)
	// Statement, invoice and account numbers are common 7-8 digit false
	// positives. Require a nearby code cue and prefer header/context cues.
	nonCodeDocument := regexp.MustCompile(`(?i)\b(statement|invoice|receipt|order|balance|account|card)\b`).MatchString(headerContext)
	type candidate struct {
		code  string
		score int
	}
	var best candidate
	for _, loc := range locs {
		raw := strings.ToUpper(text[loc[0]:loc[1]])
		if raw == strings.ToUpper(strings.TrimSpace(exclude)) {
			continue
		}
		digits := strings.TrimPrefix(raw, "G-")
		if _, err := strconv.Atoi(digits); err != nil {
			continue
		}
		start := loc[0] - 48
		if start < 0 {
			start = 0
		}
		end := loc[1] + 48
		if end > len(text) {
			end = len(text)
		}
		nearKeyword := codeKeyword.MatchString(text[start:end])
		if !nearKeyword && !headerHasKeyword {
			continue
		}
		// A long non-code document needs a header cue; body "code" mentions in
		// statements should not turn an account number into a verification code.
		if nonCodeDocument && !headerHasKeyword {
			continue
		}
		score := 0
		if len(digits) == 6 {
			score += 30
		} else {
			score += 10
		}
		if strings.HasPrefix(raw, "G-") {
			score += 15
		}
		if headerHasKeyword {
			score += 35
		}
		if nearKeyword {
			score += 25
		}
		if loc[0] <= 600 {
			score += 10
		}
		if score > best.score {
			best = candidate{code: raw, score: score}
		}
	}
	if best.score < 45 {
		return ""
	}
	return best.code
}
