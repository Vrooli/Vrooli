package accountsecurity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	admin "landing-page-business-suite-api/internal/administration"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Store is the narrow persistence seam for customer-owned session controls.
type Store interface {
	admin.ThrottleStore
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type ProviderChange struct {
	Recipient string
	Removed   bool
}
type LinkNotice func(context.Context, *sql.Tx, ProviderChange) error

type Service struct {
	linkNotice   LinkNotice
	store        Store
	throttle     *admin.AuthThrottle
	auth         *admin.UserAuthService
	reauthMaxAge time.Duration
	now          func() time.Time
}

type Options struct {
	LinkNotice   LinkNotice
	Store        Store
	Auth         *admin.UserAuthService
	ReauthMaxAge time.Duration
	Now          func() time.Time
}

func NewService(opts Options) *Service {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	maxAge := opts.ReauthMaxAge
	if maxAge <= 0 {
		maxAge = 15 * time.Minute
	}
	return &Service{linkNotice: opts.LinkNotice, store: opts.Store, throttle: admin.NewAuthThrottle(opts.Store), auth: opts.Auth, reauthMaxAge: maxAge, now: now}
}

func (s *Service) ListSessions(ctx context.Context, userID, currentSessionID string) ([]*lpbsv1.AccountSession, error) {
	rows, err := s.store.QueryContext(ctx, `
		SELECT id, created_at, last_used_at, expires_at, absolute_expires_at, auth_method, ip_address::text, user_agent
		FROM user_sessions
		WHERE user_id = $1 AND revoked = FALSE AND expires_at > NOW() AND absolute_expires_at > NOW()
		ORDER BY last_used_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list customer sessions: %w", err)
	}
	defer rows.Close()
	out := make([]*lpbsv1.AccountSession, 0)
	for rows.Next() {
		var id, authMethod string
		var createdAt, lastUsedAt, expiresAt, absoluteExpiresAt time.Time
		var ipAddress, userAgent sql.NullString
		if err := rows.Scan(&id, &createdAt, &lastUsedAt, &expiresAt, &absoluteExpiresAt, &authMethod, &ipAddress, &userAgent); err != nil {
			return nil, fmt.Errorf("scan customer session: %w", err)
		}
		out = append(out, &lpbsv1.AccountSession{
			Id: id, CreatedAt: timestamppb.New(createdAt), LastUsedAt: timestamppb.New(lastUsedAt),
			ExpiresAt: timestamppb.New(expiresAt), AbsoluteExpiresAt: timestamppb.New(absoluteExpiresAt),
			DeviceLabel: deviceLabel(userAgent.String), IpHint: maskIP(ipAddress.String),
			AuthMethod: authMethod, Current: id == currentSessionID,
		})
	}
	return out, rows.Err()
}

func (s *Service) RevokeSession(ctx context.Context, userID, sessionID string) (bool, error) {
	result, err := s.store.ExecContext(ctx, `
		UPDATE user_sessions SET revoked = TRUE, revoked_at = NOW(), revoked_reason = 'user'
		WHERE id = $1 AND user_id = $2 AND revoked = FALSE`, sessionID, userID)
	if err != nil {
		return false, fmt.Errorf("revoke customer session: %w", err)
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (s *Service) RevokeOtherSessions(ctx context.Context, userID, currentSessionID string) (int64, error) {
	result, err := s.store.ExecContext(ctx, `
		UPDATE user_sessions SET revoked = TRUE, revoked_at = NOW(), revoked_reason = 'user_others'
		WHERE user_id = $1 AND id <> $2 AND revoked = FALSE`, userID, currentSessionID)
	if err != nil {
		return 0, fmt.Errorf("revoke other customer sessions: %w", err)
	}
	return result.RowsAffected()
}

func (s *Service) sessionEmail(ctx context.Context, userID, sessionID string) (string, error) {
	var email string
	err := s.store.QueryRowContext(ctx, `
   SELECT u.email FROM users u JOIN user_sessions s ON s.user_id=u.id
   WHERE s.id=$1 AND s.user_id=$2 AND NOT s.revoked
     AND s.expires_at>NOW() AND s.absolute_expires_at>NOW()`, sessionID, userID).Scan(&email)
	return email, err
}

func (s *Service) StartReauthentication(ctx context.Context, userID, sessionID, browserBinding, ipAddress, userAgent string) (time.Time, error) {
	if admin.SignInBindingHash(browserBinding) == "" {
		return time.Time{}, admin.ErrContextInvalid
	}
	email, err := s.sessionEmail(ctx, userID, sessionID)
	if err != nil {
		return time.Time{}, err
	}
	if ok, err := s.throttle.Allow(ctx, admin.ThrottleBucket("reauth-request", email), admin.SignInPerEmail); err != nil {
		return time.Time{}, err
	} else if !ok {
		return time.Time{}, admin.ErrThrottled
	}
	started, err := s.auth.RequestSignIn(ctx, admin.SignInRequest{Email: email, IPAddress: ipAddress, UserAgent: userAgent, BrowserBinding: browserBinding, ReauthSessionID: sessionID})
	if err != nil {
		return time.Time{}, err
	}
	return started.ExpiresAt, nil
}

func (s *Service) Reauthenticate(ctx context.Context, userID, sessionID, email, code, browserBinding, ipAddress, userAgent string) (time.Time, error) {
	sessionEmail, err := s.sessionEmail(ctx, userID, sessionID)
	if err != nil {
		return time.Time{}, err
	}
	if email != "" && admin.NormalizeEmail(email) != admin.NormalizeEmail(sessionEmail) {
		return time.Time{}, admin.ErrCodeInvalid
	}
	if ok, err := s.throttle.Allow(ctx, admin.ThrottleBucket("reauth-code", sessionEmail), admin.SignInCodeAttempts); err != nil {
		return time.Time{}, err
	} else if !ok {
		return time.Time{}, admin.ErrThrottled
	}
	if err := s.auth.VerifySessionCode(ctx, sessionID, sessionEmail, code, browserBinding); err != nil {
		return time.Time{}, err
	}
	now := s.now().UTC()
	if err := s.recordVerification(ctx, userID, sessionID, now, sessionEmail); err != nil {
		return time.Time{}, err
	}
	return now, nil
}

func (s *Service) RecordReauthentication(ctx context.Context, userID, sessionID string, at time.Time) error {
	return s.recordVerification(ctx, userID, sessionID, at, "")
}

func (s *Service) recordVerification(ctx context.Context, userID, sessionID string, at time.Time, email string) error {
	// Either method ends the verification. Retire pending alternatives on
	// that session in the same commit, including an email queued before a passkey.
	var verified string
	err := s.store.QueryRowContext(ctx, `
   WITH verified AS (
     UPDATE user_sessions SET authenticated_at=$1,last_used_at=$1,
       verification_method=CASE WHEN $4='' THEN 'passkey' ELSE 'email_code' END
     WHERE auth_method NOT IN ('hosted_read','hosted_connect') AND id=$2 AND user_id=$3 AND NOT revoked AND expires_at>NOW() AND absolute_expires_at>NOW()
       AND ($4='' OR EXISTS(SELECT 1 FROM users WHERE id=$3 AND email=$4))
     RETURNING id
   ), retired AS (
     UPDATE auth_tokens t SET used_at=NOW() FROM verified v
     WHERE t.token_type=$5 AND t.used_at IS NULL AND t.request_context->>'session_id'=v.id::text
   ) SELECT id FROM verified`, at.UTC(), sessionID, userID, email, admin.SessionVerificationTokenType).Scan(&verified)
	if err != nil {
		return fmt.Errorf("update reauthentication time: %w", err)
	}
	return nil
}

// IssueAccessToken returns a replacement access token after reauthentication
// without creating another session or rotating the refresh credential.
func (s *Service) IssueAccessToken(ctx context.Context, userID, sessionID string) (string, time.Time, error) {
	var email string
	if err := s.store.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1`, userID).Scan(&email); err != nil {
		return "", time.Time{}, err
	}
	return s.auth.GenerateAccessToken(userID, email, sessionID)
}

// Match the signed owner and both deadlines at the point of use. A future
// authentication time cannot establish freshness.
const recentSession = `SELECT user_id,COALESCE(verification_method,auth_method) AS proof_method FROM user_sessions
    WHERE id=$1 AND user_id=$2 AND NOT revoked AND auth_method NOT IN ('hosted_read','hosted_connect')
    AND expires_at > $3 AND absolute_expires_at > $3
    AND authenticated_at BETWEEN $4 AND $3`

func (s *Service) IsRecent(ctx context.Context, userID, sessionID string) (bool, error) {
	now := s.now().UTC()
	var recent bool
	err := s.store.QueryRowContext(ctx, `SELECT EXISTS(`+recentSession+`)`, sessionID, userID, now, now.Add(-s.reauthMaxAge)).Scan(&recent)
	return recent, err
}

func (s *Service) SignInDeliveryStatus(ctx context.Context, email, browserBinding string) (string, string, time.Time, error) {
	var status, providerStatus, reasonClass string
	var expiresAt time.Time
	hash := admin.SignInBindingHash(browserBinding)
	if hash == "" {
		return "pending", "", time.Time{}, nil
	}
	err := s.store.QueryRowContext(ctx, `SELECT COALESCE(delivery_status, 'pending'), COALESCE(provider_status, ''), COALESCE(provider_reason_class, ''), expires_at FROM auth_tokens WHERE token_type = 'magic_link' AND lower(email) = lower($1) AND browser_binding_hash = $2 ORDER BY created_at DESC LIMIT 1`, email, hash).Scan(&status, &providerStatus, &reasonClass, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "pending", "", time.Time{}, nil
	}
	if err != nil {
		return "pending", "", time.Time{}, err
	}
	switch strings.ToLower(providerStatus) {
	case "delivered":
		status = "delivered"
	case "deferred":
		status = "deferred"
	case "bounce", "dropped", "spamreport":
		status = "rejected"
	case "processed":
		status = "pending"
	default:
		if status == "failed" {
			status = "rejected"
		} else if status != "delivered" {
			status = "pending"
		}
	}
	return status, reasonClass, expiresAt, nil
}

var chromeRE = regexp.MustCompile(`Chrome|CriOS`)
var firefoxRE = regexp.MustCompile(`Firefox|FxiOS`)
var edgeRE = regexp.MustCompile(`Edg|EdgiOS|EdgA`)

func deviceLabel(userAgent string) string {
	ua := strings.TrimSpace(userAgent)
	browser := "Browser"
	switch {
	case edgeRE.MatchString(ua):
		browser = "Edge"
	case chromeRE.MatchString(ua):
		browser = "Chrome"
	case firefoxRE.MatchString(ua):
		browser = "Firefox"
	case strings.Contains(ua, "Safari"):
		browser = "Safari"
	}
	os := "Unknown device"
	switch {
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad"):
		os = "iOS"
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "Mac OS X"):
		os = "macOS"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	return browser + " on " + os
}

func maskIP(value string) string {
	ip := net.ParseIP(strings.TrimSpace(value))
	if ip == nil {
		return "unknown"
	}
	if ip4 := ip.To4(); ip4 != nil {
		return fmt.Sprintf("%d.%d.%d.x", ip4[0], ip4[1], ip4[2])
	}
	parts := strings.Split(ip.String(), ":")
	if len(parts) >= 3 {
		return strings.Join(parts[:3], ":") + ":*"
	}
	return "*:"
}
