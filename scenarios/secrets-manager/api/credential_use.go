package main

// Credential use is deliberately separate from the general HTTP broker. A
// browser session has an origin and document binding; an SSH signer has a
// destination and principal binding. Neither operation returns a stored
// credential value to the caller.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/protectedbrowser"
)

// Grant operations are normalized to lowercase. Never normalize an arbitrary
// path or accept a query, fragment, authority, escaped separator or traversal.
var recordCountPermission = regexp.MustCompile(`^count_records:(/[a-z0-9_-]+)+$`)

func recordCountPath(operations []string) string {
	var path string
	for _, operation := range operations {
		if !recordCountPermission.MatchString(operation) {
			continue
		}
		if path != "" {
			return ""
		}
		path = strings.TrimPrefix(operation, "count_records:")
	}
	if len(path) > 160 {
		return ""
	}
	return path
}

type browserExposureClass string

const (
	browserExposureProtected    browserExposureClass = "protected_browser"
	browserExposureUnrestricted browserExposureClass = "unrestricted_session"
)

type browserSession struct {
	sharedKey                                                                         string
	HandoffID                                                                         string
	Paused                                                                            bool
	ItemRevision                                                                      int
	ID, Workspace, Actor, RunID, GrantID, ItemID, Origin, Account, DocumentID, Status string
	SubmitSelector, SuccessSelector                                                   string
	Exposure                                                                          browserExposureClass
	RecoveryEpoch                                                                     uint64
	Expires                                                                           time.Time
	Filled                                                                            []string
	GrantChain                                                                        []string
	Submission                                                                        protectedbrowser.Submission
	Confirmed                                                                         bool
	SubmitAllowed                                                                     bool
	VaultID                                                                           string
}

type browserUseInput struct {
	GrantID         string            `json:"grant_id"`
	ItemID          string            `json:"item_id"`
	RunID           string            `json:"run_id,omitempty"`
	Origin          string            `json:"origin"`
	Account         string            `json:"account"`
	DocumentID      string            `json:"document_id"`
	TargetURL       string            `json:"target_url"`
	Selectors       map[string]string `json:"selectors"`
	SubmitSelector  string            `json:"submit_selector"`
	SuccessSelector string            `json:"success_selector"`
	Exposure        string            `json:"exposure_class"`
	Allowed         []string          `json:"allowed_operations"`
	DurationSeconds int               `json:"duration_seconds"`
}

type browserActionInput struct {
	Action        string `json:"action"`
	Origin        string `json:"origin"`
	DocumentID    string `json:"document_id"`
	NavigationURL string `json:"navigation_url"`
	Success       bool   `json:"success"`
}

type browserActionResult struct {
	SessionID      string               `json:"session_id"`
	Status         string               `json:"status"`
	Origin         string               `json:"origin"`
	DocumentID     string               `json:"document_id"`
	Exposure       browserExposureClass `json:"exposure_class"`
	ClearedFields  []string             `json:"cleared_fields,omitempty"`
	RecordCount    *int                 `json:"record_count,omitempty"`
	OperationClass string               `json:"operation_class"`
}

// trustedBrowserExecutor receives plaintext only inside the trusted executor
// boundary. Its methods return metadata, never field values, DOM, cookies, or
// evaluation results. A nil executor is an explicit unsupported state.
type trustedBrowserExecutor interface {
	Prepare(context.Context, browserSession, browserUseInput) (string, error)
	Fill(context.Context, browserSession, map[string]string) ([]string, error)
	Clear(context.Context, browserSession, []string) error
	Submit(context.Context, browserSession) protectedbrowser.Submission
	Confirm(context.Context, browserSession) protectedbrowser.Confirmation
	Close(context.Context, browserSession) error
}

func (p *PasswordManager) SetTrustedBrowserExecutor(executor trustedBrowserExecutor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.browserExec = executor
}

func isCredentialOrigin(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil &&
		(u.Path == "" || u.Path == "/") && !u.ForceQuery && u.RawQuery == "" && u.Fragment == ""
}

func normalizeCredentialOrigin(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !isCredentialOrigin(parsed) {
		return "", errors.New("credential origin must be an absolute http(s) origin")
	}
	host, err := credentialHost(parsed)
	if err != nil {
		return "", err
	}
	return parsed.Scheme + "://" + host, nil
}

// Browser origins omit default ports. SSH grants always bind an explicit port.
func credentialPort(u *url.URL) (string, error) {
	port := u.Port()
	if port == "" {
		if u.Scheme == "ssh" {
			return "22", nil
		}
		return "", nil
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", errors.New("invalid credential port")
	}
	if (u.Scheme == "https" && n == 443) || (u.Scheme == "http" && n == 80) {
		return "", nil
	}
	return strconv.Itoa(int(n)), nil
}

func credentialHost(u *url.URL) (string, error) {
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid credential host")
	}
	port, err := credentialPort(u)
	if err != nil {
		return "", err
	}
	if port != "" {
		return net.JoinHostPort(host, port), nil
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]", nil
	}
	return host, nil
}

func credentialTarget(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return "", errors.New("invalid credential address")
	}
	if u.Scheme != "ssh" {
		return browserTargetOrigin(raw)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", errSSHDestinationDenied
	}
	return credentialHost(u)
}

// Login pages can have a path, query and fragment. Compare only their
// origin to the grant, keeping the grant itself strictly origin-only.
func browserTargetOrigin(raw string) (string, error) {
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" || target.User != nil {
		return "", errBrowserAuthorizationRequired
	}
	return normalizeCredentialOrigin(target.Scheme + "://" + target.Host)
}

func (p *PasswordManager) browserGrantChain(ctx context.Context, grant grantRecord, actor, item string) ([]string, error) {
	chain, err := p.checkedGrantChain(ctx, grant, actor, item, "inject", time.Now().UTC())
	if err != nil {
		return nil, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, session := range p.browsers {
		if session.Workspace == grant.WorkspaceID && session.Paused && session.Status == "active" && session.Expires.After(time.Now()) && contains(chain, session.GrantID) {
			return nil, errAccessDenied
		}
	}
	return chain, nil
}

func credentialLifetime(seconds int) int {
	if seconds <= 0 || seconds > 300 {
		return 120
	}
	return seconds
}

// One-use and rolling permissions, including those derived from rules, must
// be consumed at the point of use. A failed count cannot release a handle.
func (p *PasswordManager) consumeCredentialGrant(ctx context.Context, workspace string, grant grantRecord) error {
	if grant.OneUse || grant.Rolling || grant.CreatedBy == "access-rule" {
		if err := p.consumeGrantUse(ctx, workspace, grant.ID); err != nil {
			return errAccessDenied
		}
	}
	return nil
}

func browserGrantOrigin(grant grantRecord, input browserUseInput) (string, error) {
	origin, err := normalizeCredentialOrigin(input.Origin)
	if err != nil {
		return "", err
	}
	grantOrigin, err := normalizeCredentialOrigin(grant.Target)
	if err != nil || grantOrigin != origin {
		return "", errAccessDenied
	}
	return origin, nil
}

func validateProtectedLogin(input browserUseInput) error {
	if strings.TrimSpace(input.Account) == "" {
		return errors.New("browser account is required")
	}
	exposure := browserExposureClass(strings.TrimSpace(input.Exposure))
	if exposure == "" {
		exposure = browserExposureProtected
	}
	if exposure != browserExposureProtected && exposure != browserExposureUnrestricted {
		return fmt.Errorf("unsupported browser exposure class: %s", exposure)
	}
	if exposure == browserExposureUnrestricted {
		return errors.New("unrestricted browser sessions require an explicit broader exposure class")
	}
	if !contains(input.Allowed, "login") {
		return errors.New("browser login operation must be explicitly allowed")
	}
	return nil
}

func (p *PasswordManager) browserLoginRevision(ctx context.Context, workspace, origin string, grant grantRecord, input browserUseInput) (int, error) {
	item, err := p.loadItemRecord(ctx, workspace, grant.VaultID, input.ItemID)
	if err != nil {
		return 0, err
	}
	if err := p.checkVaultRead(ctx, workspace, grant.VaultID); err != nil {
		return 0, err
	}
	itemOrigin, err := browserTargetOrigin(item.Meta.URI)
	if err != nil || itemOrigin != origin || item.Meta.Trashed || item.Meta.Type != "login" || item.Meta.Username != input.Account || !grantAvailable(grant) {
		return 0, errAccessDenied
	}
	return item.Meta.Revision, nil
}

func prepareBrowserDocument(ctx context.Context, executor trustedBrowserExecutor, session *browserSession, input browserUseInput) error {
	if strings.TrimSpace(input.TargetURL) != "" {
		targetOrigin, targetErr := browserTargetOrigin(input.TargetURL)
		if targetErr != nil || targetOrigin != session.Origin || len(input.Selectors) == 0 {
			return errBrowserAuthorizationRequired
		}
		documentID, prepareErr := executor.Prepare(ctx, *session, input)
		if prepareErr != nil || strings.TrimSpace(documentID) == "" {
			return errBrowserExecutorFailed
		}
		session.DocumentID = documentID
	} else if strings.TrimSpace(input.DocumentID) == "" {
		return errors.New("browser target_url or document_id is required")
	}
	return nil
}

func (p *PasswordManager) startBrowserExecutor(ctx context.Context, session *browserSession, input browserUseInput, grant grantRecord) error {
	p.mu.RLock()
	executor := p.browserExec
	p.mu.RUnlock()
	if executor == nil {
		return errCredentialExecutorUnsupported
	}
	if err := prepareBrowserDocument(ctx, executor, session, input); err != nil {
		return err
	}
	if err := p.consumeCredentialGrant(ctx, session.Workspace, grant); err != nil {
		if input.TargetURL != "" {
			_ = executor.Close(ctx, *session)
		}
		return err
	}
	return nil
}

func (p *PasswordManager) createBrowserSession(ctx context.Context, workspace, actor string, input browserUseInput) (browserSession, error) {
	p.credentialUseMu.Lock()
	defer p.credentialUseMu.Unlock()
	grant, err := p.getGrant(ctx, workspace, input.GrantID)
	if err != nil {
		return browserSession{}, errAccessDenied
	}
	chain, err := p.browserGrantChain(ctx, grant, actor, input.ItemID)
	if err != nil {
		return browserSession{}, errAccessDenied
	}
	origin, err := browserGrantOrigin(grant, input)
	if err != nil {
		return browserSession{}, err
	}
	if err := validateProtectedLogin(input); err != nil {
		return browserSession{}, err
	}
	revision, err := p.browserLoginRevision(ctx, workspace, origin, grant, input)
	if err != nil {
		return browserSession{}, err
	}
	input.DurationSeconds = credentialLifetime(input.DurationSeconds)
	recoveryEpoch, err := p.currentRecoveryEpoch(ctx, workspace)
	if err != nil {
		return browserSession{}, err
	}
	session := browserSession{
		ItemRevision: revision, GrantChain: chain, VaultID: grant.VaultID, SubmitAllowed: contains(input.Allowed, "submit"),
		ID: uuid.NewString(), Workspace: workspace, Actor: actor, RunID: strings.TrimSpace(input.RunID), GrantID: grant.ID,
		ItemID: input.ItemID, Origin: origin, Account: input.Account, DocumentID: input.DocumentID,
		SubmitSelector: input.SubmitSelector, SuccessSelector: input.SuccessSelector,
		Exposure: browserExposureProtected, Status: "active", RecoveryEpoch: recoveryEpoch, Expires: time.Now().UTC().Add(time.Duration(input.DurationSeconds) * time.Second),
	}
	if grant.ExpiresAt.Before(session.Expires) {
		session.Expires = grant.ExpiresAt
	}
	if err := p.startBrowserExecutor(ctx, &session, input, grant); err != nil {
		return browserSession{}, err
	}
	p.mu.Lock()
	p.browsers[session.ID] = session
	p.mu.Unlock()
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "browser.session.create", ItemID: input.ItemID, Outcome: "success", Detail: "origin and document bound trusted executor"})
	return session, nil
}

func (p *PasswordManager) browserSessionFor(workspace, actor, id string) (browserSession, error) {
	current, epochErr := p.currentRecoveryEpoch(context.Background(), workspace)
	p.mu.Lock()
	session, ok := p.browsers[id]
	if !ok || session.Workspace != workspace || session.Actor != actor || session.Status != "active" {
		p.mu.Unlock()
		return browserSession{}, errAccessDenied
	}
	if epochErr != nil || session.RecoveryEpoch != current {
		session.Status = "recovery_invalidated"
		p.browsers[id] = session
		executor := p.browserExec
		p.mu.Unlock()
		if executor != nil {
			_ = executor.Close(context.Background(), session)
		}
		return browserSession{}, errAccessDenied
	}
	if time.Now().UTC().After(session.Expires) {
		session.Status = "expired"
		p.browsers[id] = session
		executor := p.browserExec
		p.mu.Unlock()
		if executor != nil {
			_ = executor.Close(context.Background(), session)
		}
		return browserSession{}, errAccessDenied
	}
	p.mu.Unlock()
	return session, nil
}
