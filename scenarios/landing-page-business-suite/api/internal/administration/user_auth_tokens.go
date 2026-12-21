package administration

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/vrooli/api-core/consumeridentity"
)

// RefreshTokens validates a refresh token and returns a new token pair.
func (s *UserAuthService) RefreshTokens(ctx context.Context, refreshToken string) (*TokenPair, error) {
	return s.RefreshTokensFromSource(ctx, refreshToken, RefreshSourceBody)
}

// RefreshTokensFromSource applies the cookie-only grace policy. Body-token
// clients retain strict single-use replay detection.
func (s *UserAuthService) RefreshTokensFromSource(ctx context.Context, refreshToken string, source RefreshSource) (*TokenPair, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil, ErrTokenInvalid
	}

	tokenHash := HashToken(refreshToken)

	// Find session by refresh token hash
	var sessionID, userID string
	var expiresAt, absoluteExpiresAt time.Time
	var revoked bool

	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, expires_at, absolute_expires_at, revoked
		FROM user_sessions
		WHERE refresh_token_hash = $1
	`, tokenHash).Scan(&sessionID, &userID, &expiresAt, &absoluteExpiresAt, &revoked)

	if errors.Is(err, sql.ErrNoRows) {
		return s.resolveRetiredRefresh(ctx, tokenHash, source)
	}
	if err != nil {
		return nil, fmt.Errorf("query session: %w", err)
	}

	if revoked {
		return nil, ErrSessionRevoked
	}

	now := time.Now().UTC()
	if now.After(absoluteExpiresAt) {
		_, _ = s.db.ExecContext(ctx, `UPDATE user_sessions SET revoked = TRUE, revoked_at = NOW(), revoked_reason = 'expired' WHERE id = $1`, sessionID)
		return nil, ErrSessionExpired
	}
	if now.After(expiresAt) {
		return nil, ErrTokenExpired
	}

	// Get user
	user, err := s.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}

	// Generate new refresh token
	newRefreshBytes := make([]byte, 32)
	if _, err := rand.Read(newRefreshBytes); err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}
	newRefreshToken := hex.EncodeToString(newRefreshBytes)
	newRefreshHash := HashToken(newRefreshToken)
	// Sign before replacing the only credential the client can present.
	accessToken, accessExpiresAt, err := s.GenerateAccessToken(user.ID, user.Email, sessionID)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	newExpiresAt := time.Now().UTC().Add(s.idleTTL)
	if newExpiresAt.After(absoluteExpiresAt) {
		newExpiresAt = absoluteExpiresAt
	}
	// Only the winning update retires the previous proof. Use the same
	// statement for both writes so a failure leaves the session retryable.
	// A matching history row from an interrupted legacy rotation starts its
	// grace period at the actual handoff.
	result, err := s.db.ExecContext(ctx, `
 WITH rotated AS (
  UPDATE user_sessions SET refresh_token_hash=$1, expires_at=$2, last_used_at=NOW()
  WHERE id=$3 AND refresh_token_hash=$4 AND revoked=FALSE
    AND expires_at>clock_timestamp() AND absolute_expires_at>clock_timestamp()
  RETURNING id,refresh_token_family_id
 )
 INSERT INTO refresh_token_history(refresh_token_hash,session_id,family_id,retired_at)
 SELECT $4,id,refresh_token_family_id,clock_timestamp() FROM rotated
 ON CONFLICT (refresh_token_hash) DO UPDATE SET retired_at=EXCLUDED.retired_at
 WHERE refresh_token_history.session_id=EXCLUDED.session_id AND refresh_token_history.family_id=EXCLUDED.family_id`,
		newRefreshHash, newExpiresAt, sessionID, tokenHash)
	if err != nil {
		return nil, fmt.Errorf("rotate session: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("inspect rotated session: %w", err)
	}
	if rows != 1 {
		return s.resolveRetiredRefresh(ctx, tokenHash, source)
	}

	return &TokenPair{
		AccessToken:      accessToken,
		RefreshToken:     newRefreshToken,
		ExpiresAt:        accessExpiresAt,
		TokenType:        "Bearer",
		SessionExpiresAt: newExpiresAt,
	}, nil
}

// A lost rotation race and a later replay must evaluate the same durable
// retirement, revocation and expiry facts. Only browser cookies have grace.
func (s *UserAuthService) resolveRetiredRefresh(ctx context.Context, hash string, source RefreshSource) (*TokenPair, error) {
	var session, user, family string
	var retired, expires, absolute time.Time
	var revoked bool
	err := s.db.QueryRowContext(ctx, `
 SELECT h.session_id, s.user_id, h.family_id, h.retired_at, s.expires_at, s.absolute_expires_at, s.revoked
 FROM refresh_token_history h JOIN user_sessions s ON s.id=h.session_id AND s.refresh_token_family_id=h.family_id
 WHERE h.refresh_token_hash=$1`, hash).Scan(&session, &user, &family, &retired, &expires, &absolute, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTokenInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("read refresh history: %w", err)
	}
	now := time.Now().UTC()
	if source == RefreshSourceCookie && !revoked && now.Before(expires) && now.Before(absolute) && now.Sub(retired) <= s.refreshGrace {
		owner, err := s.GetUserByID(ctx, user)
		if err != nil {
			return nil, fmt.Errorf("get user for refresh grace: %w", err)
		}
		access, until, err := s.GenerateAccessToken(owner.ID, owner.Email, session)
		if err != nil {
			return nil, err
		}
		return &TokenPair{AccessToken: access, ExpiresAt: until, TokenType: "Bearer", SessionExpiresAt: expires, GraceResponse: true}, nil
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE user_sessions SET revoked=TRUE,revoked_at=NOW(),revoked_reason='reuse' WHERE refresh_token_family_id=$1 AND revoked=FALSE`, family); err != nil {
		return nil, fmt.Errorf("revoke replayed session: %w", err)
	}
	return nil, ErrSessionRevoked
}

// ValidateAccessToken validates a JWT access token and returns the claims.
func (s *UserAuthService) ValidateAccessToken(tokenString string) (*UserClaims, error) {
	tokenString = strings.TrimSpace(tokenString)
	if tokenString == "" {
		return nil, ErrTokenInvalid
	}
	if err := s.refreshConsumerSigningKeyset(); err != nil {
		return nil, ErrTokenInvalid
	}
	claims, err := consumeridentity.NewVerifier(s.consumerKeySetAt(time.Now().UTC()), s.jwtIssuer, s.consumerLeeway).Verify(tokenString)
	if err != nil {
		if errors.Is(err, consumeridentity.ErrExpired) {
			return nil, ErrTokenExpired
		}
		return nil, ErrTokenInvalid
	}
	// A delegated credit assertion is never a customer session.
	if claims.Credit != nil {
		return nil, ErrTokenInvalid
	}
	return &UserClaims{UserID: claims.UserID, Email: claims.Email, SessionID: claims.SessionID, RegisteredClaims: registeredClaims(claims)}, nil
}

func registeredClaims(claims consumeridentity.Claims) jwt.RegisteredClaims {
	return jwt.RegisteredClaims{
		Issuer:    claims.Issuer,
		Audience:  jwt.ClaimStrings(claims.Audience),
		Subject:   claims.Subject,
		ExpiresAt: jwt.NewNumericDate(time.Unix(claims.ExpiresAt, 0)),
		IssuedAt:  jwt.NewNumericDate(time.Unix(claims.IssuedAt, 0)),
		NotBefore: jwt.NewNumericDate(time.Unix(claims.NotBefore, 0)),
	}
}

// PublicKeySet returns the currently active public keys. Expired overlap keys
// are omitted even if the process has not restarted since the rotation.
func (s *UserAuthService) PublicKeySet() ([]byte, error) {
	if err := s.refreshConsumerSigningKeyset(); err != nil {
		return nil, errors.New("consumer signing authority could not be refreshed")
	}
	return s.consumerKeySetAt(time.Now().UTC()).JWKS()
}

func (s *UserAuthService) consumerKeySetAt(now time.Time) *consumeridentity.KeySet {
	s.consumerKeyMu.RLock()
	defer s.consumerKeyMu.RUnlock()
	return s.consumerKeySetAtLocked(now)
}

func (s *UserAuthService) consumerKeySetAtLocked(now time.Time) *consumeridentity.KeySet {
	set := consumeridentity.NewKeySet(s.consumerCurrentPublic)
	for _, previous := range s.consumerPreviousKeys {
		if previous.Key == nil || previous.ID == s.consumerCurrentPublic.ID {
			continue
		}
		if expires, ok := s.consumerPreviousKeyExpirations[previous.ID]; ok && !now.Before(expires) {
			continue
		}
		set.Add(previous)
	}
	return set
}

// Logout revokes the session associated with the given session ID.
func (s *UserAuthService) Logout(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil
	}

	_, err := s.db.ExecContext(ctx, `
		UPDATE user_sessions
		SET revoked = TRUE
		WHERE id = $1
	`, sessionID)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}

	s.log("user_logout", map[string]interface{}{
		"level":      "info",
		"session_id": sessionID,
	})

	return nil
}

// LogoutAllSessions revokes all sessions for a user except the current one.
func (s *UserAuthService) LogoutAllSessions(ctx context.Context, userID, exceptSessionID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}

	_, err := s.db.ExecContext(ctx, `
		UPDATE user_sessions
		SET revoked = TRUE
		WHERE user_id = $1 AND id != $2
	`, userID, exceptSessionID)
	if err != nil {
		return fmt.Errorf("revoke all sessions: %w", err)
	}

	return nil
}
