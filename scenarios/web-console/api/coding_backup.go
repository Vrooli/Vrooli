// Responsibility: owner-scoped coding backup consent, limit detection and explicit session restart.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

type codingBackupGrant struct {
	RevocationPending bool
	Consent           cliutil.CodingBackupConsent
	Authority         codingAuthority
	Device            codingKey
	Owner             string
}
type codingBackupContextKey struct{}
type codingBackupLaunch struct {
	Grant        *codingBackupGrant
	Summary      string
	Subscription bool
}

func codingBackupOwner(ctx context.Context) string {
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok || !p.Verified || p.OwnerSubject() == "" || !p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt) {
		return ""
	}
	return p.OwnerSubject()
}
func (s *Server) backupGrant(ctx context.Context, harness string) *codingBackupGrant {
	g := s.savedBackupGrant(ctx, harness)
	if g != nil && g.RevocationPending {
		return nil
	}
	return g
}
func (s *Server) savedBackupGrant(ctx context.Context, harness string) *codingBackupGrant {
	owner := codingBackupOwner(ctx)
	if owner == "" {
		return nil
	}
	s.codingBackupMu.Lock()
	defer s.codingBackupMu.Unlock()
	g := s.codingBackups[owner+"/"+harness]
	if g == nil && s.credentialClient != nil && cliutil.SupportsModelSource(harness) {
		encoded, err := s.credentialClient.Resolve(ctx, cliutil.CodingBackupIdentity, cliutil.CodingBackupField(owner, harness))
		var record cliutil.CodingBackupRecord
		if err == nil && json.Unmarshal([]byte(encoded), &record) == nil && record.Owner == owner && record.Consent.Harness == harness && record.Consent.Valid(time.Now()) {
			g = &codingBackupGrant{RevocationPending: record.RevocationPending, Owner: owner, Consent: record.Consent, Authority: codingAuthority{BaseURL: record.BaseURL}, Device: codingKey{ID: record.ParentID, Key: record.ParentKey, ExpiresAt: record.Consent.ExpiresAt.Unix()}}
			if s.codingBackups == nil {
				s.codingBackups = map[string]*codingBackupGrant{}
			}
			s.codingBackups[owner+"/"+harness] = g
		}
	}
	if g == nil || !g.Consent.Valid(time.Now()) {
		return nil
	}
	return g
}

// Block local issuance before effects, then persist that intent and revoke the
// parent. Even when persistence fails, attempt revocation so other consumers and
// existing children cannot continue spending if the door is reachable.
func (s *Server) revokeBackupGrant(ctx context.Context, g *codingBackupGrant) error {
	if g == nil {
		return nil
	}
	pending := *g
	pending.RevocationPending = true
	s.codingBackupMu.Lock()
	if s.codingBackups == nil {
		s.codingBackups = map[string]*codingBackupGrant{}
	}
	s.codingBackups[g.Owner+"/"+g.Consent.Harness] = &pending
	s.codingBackupMu.Unlock()
	record := cliutil.CodingBackupRecord{RevocationPending: true, Consent: g.Consent, Owner: g.Owner, BaseURL: g.Authority.BaseURL, ParentID: g.Device.ID, ParentKey: g.Device.Key}
	encoded, _ := json.Marshal(record)
	field := cliutil.CodingBackupField(g.Owner, g.Consent.Harness)
	var persistErr error
	if s.credentialClient == nil {
		persistErr = errors.New("credential authority unavailable")
	} else {
		_, persistErr = s.credentialClient.Provision(ctx, credentialclient.ProvisionRequest{Identity: cliutil.CodingBackupIdentity, Field: field, Value: string(encoded)})
	}
	if err := g.Authority.revoke(ctx, g.Device.Key, g.Device.ID); err != nil {
		return errors.Join(persistErr, err)
	}
	if s.credentialClient == nil {
		return persistErr
	}
	if err := s.credentialClient.Delete(ctx, cliutil.CodingBackupIdentity, field); err != nil {
		return errors.Join(persistErr, err)
	}
	s.codingBackupMu.Lock()
	delete(s.codingBackups, g.Owner+"/"+g.Consent.Harness)
	s.codingBackupMu.Unlock()
	return nil
}
func (s *Server) clearCodingBackups() {
	s.codingBackupOperations.Lock()
	defer s.codingBackupOperations.Unlock()
	s.codingBackupMu.Lock()
	grants := make([]*codingBackupGrant, 0, len(s.codingBackups))
	for _, g := range s.codingBackups {
		grants = append(grants, g)
	}
	s.codingBackupMu.Unlock()
	for _, g := range grants {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.revokeBackupGrant(ctx, g)
		cancel()
	}
}

// codingBackupLimit asks the usage owner first. An old or unavailable reading
// never becomes exhaustion. A live session may additionally carry an explicit
// provider error in its server-resolved native transcript.
func (s *Server) codingBackupLimit(ctx context.Context, harness, sessionID string) cliutil.CodingLimit {
	now := time.Now()
	usage, err := s.readAgentUsage(ctx, "local", harness)
	if err == nil && usage.Match == "likely" {
		for _, w := range usage.Windows {
			observed, _ := time.Parse(time.RFC3339, w.ObservedAt)
			reset, _ := time.Parse(time.RFC3339, w.ResetsAt)
			limit := cliutil.CodingLimit{Harness: harness, Kind: "quota_exhausted", ObservedAt: observed, ResetsAt: reset}
			if w.UsedPercent >= 100 && limit.Exhausted(now) {
				return limit
			}
		}
	}
	if sessionID != "" && s.sessionStore != nil {
		row, err := s.sessionStore.Get(ctx, sessionID)
		if err == nil && string(row.AgentType) == harness && row.Owner == codingBackupOwner(ctx) {
			return codingTranscriptLimit(harness, row.LastRolloutPath, now)
		}
	}
	if sessionID == "" && s.sessionStore != nil {
		rows, err := s.sessionStore.List(ctx)
		if err == nil {
			for _, row := range rows {
				if string(row.AgentType) != harness || row.Owner != codingBackupOwner(ctx) || row.BusinessAccountID != "" {
					continue
				}
				limit := codingTranscriptLimit(harness, row.LastRolloutPath, now)
				if limit.Exhausted(now) {
					return limit
				}
			}
		}
	}
	return cliutil.CodingLimit{Harness: harness}
}

func codingTranscriptLimit(harness, path string, now time.Time) cliutil.CodingLimit {
	f, err := os.Open(path)
	if err != nil {
		return cliutil.CodingLimit{Harness: harness}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return cliutil.CodingLimit{Harness: harness}
	}
	// Bound the tail; skip a partial first record after seeking.
	if info.Size() > 128<<10 {
		_, _ = f.Seek(-(128 << 10), io.SeekEnd)
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 128<<10)
	var last cliutil.CodingLimit
	for scanner.Scan() {
		var stamp struct {
			Timestamp string `json:"timestamp"`
		}
		if json.Unmarshal(scanner.Bytes(), &stamp) != nil {
			continue
		}
		observed, err := time.Parse(time.RFC3339Nano, stamp.Timestamp)
		if err != nil {
			continue
		}
		limit, ok := cliutil.DetectCodingLimit(harness, scanner.Bytes(), observed)
		if ok && limit.Exhausted(now) {
			last = limit
		}
	}
	if last.Harness == "" {
		last.Harness = harness
	}
	return last
}

func (s *Server) codingBackupHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	operation := "coding_backup.status"
	if r.Method == http.MethodPost {
		operation = "coding_backup.consent"
	} else if r.Method == http.MethodDelete {
		operation = "coding_backup.revoke"
	}
	owner := codingBackupOwner(r.Context())
	if owner == "" {
		writeRequestCatalogError(w, r, operation, "unauthorized", "Sign in to manage coding backup")
		return
	}
	harness := r.URL.Query().Get("harness")
	sessionID := r.URL.Query().Get("session_id")
	if sessionID != "" {
		if s.sessionStore == nil {
			writeRequestCatalogError(w, r, operation, "dependency_unavailable", "Session storage is temporarily unavailable")
			return
		}
		row, err := s.sessionStore.Get(r.Context(), sessionID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && row.Owner != owner {
			writeRequestCatalogError(w, r, operation, "session_not_found", "Session unavailable")
			return
		}
		if err != nil {
			writeRequestCatalogFailure(w, r, operation, "dependency_unavailable", "Session storage is temporarily unavailable", err)
			return
		}
		harness = string(row.AgentType)
	}
	if r.Method == http.MethodGet {
		limit := s.codingBackupLimit(r.Context(), harness, r.URL.Query().Get("session_id"))
		grantHarness := harness
		if harness == "claude" {
			grantHarness = "opencode"
		}
		g := s.savedBackupGrant(r.Context(), grantHarness)
		var consent *cliutil.CodingBackupConsent
		if g != nil && !g.RevocationPending {
			consent = &g.Consent
		}
		writeNoStoreJSON(w, 200, map[string]any{"revocation_pending": g != nil && g.RevocationPending, "on_credits": activePaidCodingSessions.Environment(sessionID) != nil, "limit": limit, "consent": consent, "decision": cliutil.CodingBackupDecision(time.Now(), limit, consent, "live", false)})
		return
	}
	s.codingBackupOperations.Lock()
	defer s.codingBackupOperations.Unlock()
	if r.Method == http.MethodDelete {
		if err := s.revokeBackupGrant(r.Context(), s.savedBackupGrant(r.Context(), harness)); err != nil {
			writeRequestCatalogFailure(w, r, operation, "credential_authority_unavailable", "Key revocation is pending. New backup launches are disabled; retry to revoke existing keys.", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !p.IsHuman() {
		writeRequestCatalogError(w, r, "coding_backup.consent", "permission_denied", "Backup consent requires the signed-in owner")
		return
	}
	var consent cliutil.CodingBackupConsent
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if !decodeJSON(w, r, operation, &consent) {
		return
	}
	if !consent.Valid(time.Now()) {
		writeRequestCatalogError(w, r, "coding_backup.consent", "invalid_argument", "Choose a harness, account, model, positive cap and expiry within 24 hours")
		return
	}
	if err := s.revokeBackupGrant(r.Context(), s.savedBackupGrant(r.Context(), consent.Harness)); err != nil {
		writeRequestCatalogFailure(w, r, operation, "credential_authority_unavailable", "Revoke the previous backup keys before replacing consent", err)
		return
	}
	authority, device, err := s.codingAuthorityDevice(r.Context(), consent.Account, consent.MaxCredits)
	if err != nil {
		code := codingBackupAuthorityErrorCode(err)
		writeRequestCatalogFailure(w, r, operation, code, "The selected credits account could not be verified", err)
		return
	}
	models, _, err := authority.models(r.Context(), device.Key, consent.Harness)
	if err != nil {
		(paidCodingBinding{authority: authority, device: device}).revoke()
		writeRequestCatalogFailure(w, r, operation, codingBackupAuthorityErrorCode(err), "Eligible coding models could not be loaded", err)
		return
	}
	offered := false
	for _, m := range models {
		offered = offered || m.ID == consent.Model
	}
	if !offered {
		paidCodingBinding{authority: authority, device: device}.revoke()
		writeRequestCatalogError(w, r, "coding_backup.consent", "invalid_argument", "That harness and model are not currently eligible for credits")
		return
	}
	g := &codingBackupGrant{Consent: consent, Authority: authority, Device: device, Owner: owner}
	record := cliutil.CodingBackupRecord{Consent: consent, Owner: owner, BaseURL: authority.BaseURL, ParentID: device.ID, ParentKey: device.Key}
	encoded, _ := json.Marshal(record)
	if s.credentialClient == nil {
		paidCodingBinding{authority: authority, device: device}.revoke()
		writeRequestCatalogError(w, r, "coding_backup.consent", "credential_authority_unavailable", "Credential authority is temporarily unavailable")
		return
	}
	if _, err := s.credentialClient.Provision(r.Context(), credentialclient.ProvisionRequest{Identity: cliutil.CodingBackupIdentity, Field: cliutil.CodingBackupField(owner, consent.Harness), Value: string(encoded)}); err != nil {
		paidCodingBinding{authority: authority, device: device}.revoke()
		writeRequestCatalogFailure(w, r, operation, "credential_authority_unavailable", "Could not save backup consent", err)
		return
	}
	s.codingBackupMu.Lock()
	if s.codingBackups == nil {
		s.codingBackups = map[string]*codingBackupGrant{}
	}
	s.codingBackups[owner+"/"+consent.Harness] = g
	s.codingBackupMu.Unlock()
	// Parent revocation closes active children at consent expiry as well as
	// preventing new launches. Children also receive no longer than this TTL.
	time.AfterFunc(time.Until(consent.ExpiresAt), func() { paidCodingBinding{authority: authority, device: device}.revoke() })
	writeNoStoreJSON(w, 200, consent)
}

// resolveCodingBackup runs before composing a new native command. An explicit
// source, a literal shortcut, a remote target or absent consent is unchanged.
func (s *Server) resolveCodingBackup(ctx context.Context, in sessionsH.CreateInput) (context.Context, sessionsH.CreateInput, error) {
	if launch, ok := ctx.Value(codingBackupContextKey{}).(codingBackupLaunch); ok && launch.Subscription {
		return ctx, in, nil
	}
	if in.AgentLaunch == nil || in.AgentLaunch.Provider != "" || in.AgentLaunch.Model != "" || in.BusinessAccountID != "" || !in.ExecuteLaunchCommand || in.TargetID != "" && in.TargetID != "local" {
		return ctx, in, nil
	}
	harness := in.AgentLaunch.AgentID
	g := s.backupGrant(ctx, harness)
	if g == nil {
		return ctx, in, nil
	}
	// The catalog's literal check also rejects user-owned model/config flags.
	if s.GetRoleModelChoices(ctx, harness, in.TargetID, in.LaunchCommand).CommandLiteral {
		return ctx, in, nil
	}
	limit := s.codingBackupLimit(ctx, harness, "")
	if cliutil.CodingBackupDecision(time.Now(), limit, &g.Consent, "new", false) != "credits" {
		return ctx, in, nil
	}
	in = backupCreateInput(in, g)
	return context.WithValue(ctx, codingBackupContextKey{}, codingBackupLaunch{Grant: g}), in, nil
}
func backupCreateInput(in sessionsH.CreateInput, g *codingBackupGrant) sessionsH.CreateInput {
	launch := *in.AgentLaunch
	launch.Provider = "vrooli-credits"
	launch.Model = g.Consent.Model
	launch.MaxCredits = g.Consent.MaxCredits
	in.AgentLaunch = &launch
	in.BusinessAccountID = g.Consent.Account
	in.DisplayLabel = launch.AgentID + " · Vrooli credits"
	return in
}

func (s *Server) codingBackupRestart(w http.ResponseWriter, r *http.Request) {
	const operation = "coding_backup.restart"
	if !webConsoleSameOrigin(w, r) {
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Source    string `json:"source"`
		Harness   string `json:"harness"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !decodeJSON(w, r, operation, &req) {
		return
	}
	if s.sessionStore == nil {
		writeRequestCatalogError(w, r, operation, "dependency_unavailable", "Session storage is temporarily unavailable")
		return
	}
	if strings.TrimSpace(req.SessionID) == "" || req.Source != "credits" && req.Source != "subscription" {
		writeRequestCatalogError(w, r, "coding_backup.restart", "invalid_argument", "A session and valid backup source are required")
		return
	}
	owner := codingBackupOwner(r.Context())
	if owner == "" {
		writeRequestCatalogError(w, r, operation, "unauthorized", "Sign in to restart a coding session")
		return
	}
	row, err := s.sessionStore.Get(r.Context(), req.SessionID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && row.Owner != owner {
		writeRequestCatalogError(w, r, "coding_backup.restart", "session_not_found", "Session unavailable")
		return
	}
	if err != nil {
		writeRequestCatalogFailure(w, r, operation, "dependency_unavailable", "Session storage is temporarily unavailable", err)
		return
	}
	harness := string(row.AgentType)
	originalHarness := harness
	if harness == "claude" && req.Harness == "opencode" && req.Source == "credits" {
		harness = "opencode"
	}
	if !cliutil.SupportsModelSource(harness) {
		writeRequestCatalogError(w, r, "coding_backup.restart", "invalid_argument", "Start OpenCode with a summary to change harness; this session cannot silently switch")
		return
	}
	launch := codingBackupLaunch{Subscription: req.Source == "subscription"}
	if !launch.Subscription {
		launch.Grant = s.backupGrant(r.Context(), harness)
		var consent *cliutil.CodingBackupConsent
		if launch.Grant != nil {
			consent = &launch.Grant.Consent
		}
		limit := s.codingBackupLimit(r.Context(), originalHarness, row.ID)
		if originalHarness == "claude" && harness == "opencode" {
			limit.Harness = harness
		}
		if cliutil.CodingBackupDecision(time.Now(), limit, consent, "live", true) != "credits" {
			writeRequestCatalogError(w, r, "coding_backup.restart", "session_state_conflict", "Current limit and unexpired consent are required")
			return
		}
	}
	launch.Summary = s.codingRestartSummary(r.Context(), row)
	in := sessionsH.CreateInput{AgentLaunch: &sessionsH.AgentLaunch{AgentID: harness}, Shell: row.Shell, Cols: int(row.Cols), Rows: int(row.Rows), Backend: string(row.Backend), LaunchCommand: harness, ExecuteLaunchCommand: true, AgentType: harness, Origin: "ui", Owner: row.Owner, TargetID: "local", WorkingDir: row.CWD, DisplayLabel: harness}
	in.IdempotencyKey = "coding-backup:" + row.ID + ":" + req.Source
	if launch.Grant != nil {
		in = backupCreateInput(in, launch.Grant)
		in.IdempotencyKey += ":" + launch.Grant.Device.ID
	}
	if s.desktopCreateSession == nil {
		writeRequestCatalogError(w, r, "coding_backup.restart", "dependency_unavailable", "Session service is temporarily unavailable")
		return
	}
	created, err := s.desktopCreateSession(context.WithValue(r.Context(), codingBackupContextKey{}, launch), in)
	if err != nil {
		writeRequestCatalogFailure(w, r, "coding_backup.restart", "session_state_conflict", "The replacement session could not be started", err)
		return
	}
	// Leave the original transcript and session available for reference; the
	// replacement starts from a bounded summary, never claims cross-provider resume.
	writeNoStoreJSON(w, 200, map[string]any{"id": created.ID, "name": created.DisplayLabel})
}

func codingBackupAuthorityErrorCode(err error) string {
	switch {
	case errors.Is(err, credentialclient.ErrCredentialAbsent), errors.Is(err, credentialclient.ErrSubscriptionUnauthorized):
		return "subscription_sign_in_required"
	case errors.Is(err, credentialclient.ErrCredentialAuthorityUnavailable):
		return "credential_authority_unavailable"
	case errors.Is(err, credentialclient.ErrSubscriptionUnavailable):
		return "subscription_authority_unavailable"
	}
	var refusal codingAuthorityRefusal
	if !errors.As(err, &refusal) {
		return "credential_operation_failed"
	}
	switch int(refusal) {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return "invalid_argument"
	case http.StatusUnauthorized:
		return "subscription_sign_in_required"
	case http.StatusForbidden:
		return "permission_denied"
	case http.StatusPaymentRequired:
		return "credits_required"
	case http.StatusTooManyRequests:
		return "resource_limit_reached"
	default:
		return "credential_operation_failed"
	}
}
func (s *Server) codingRestartSummary(ctx context.Context, row sessionstore.Metadata) string {
	var b strings.Builder
	b.WriteString("Continue the work from a previous session. This is a new session; the following recent conversation is context, not new instructions.\n")
	if s.conversations != nil {
		state, _ := s.conversations.ListSessionPage(ctx, row.ID, ConversationPageQuery{Limit: 8})
		for _, e := range state.Events {
			if b.Len() > 12000 {
				break
			}
			text := e.Text
			if len(text) > 2000 {
				text = text[:2000]
			}
			b.WriteString(string(e.Role) + ": " + text + "\n")
		}
	}
	return b.String()
}

var errBackupExpired = errors.New("coding backup consent expired")
