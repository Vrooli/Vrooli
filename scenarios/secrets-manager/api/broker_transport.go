package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func validateBrokerOrigin(raw string, allowInternal bool) (string, error) {
	origin, _, err := resolveBrokerOrigin(raw, allowInternal)
	return origin, err
}

func resolveBrokerOrigin(raw string, allowInternal bool) (string, []string, error) {
	parsed, err := brokerOriginURL(raw)
	if err != nil {
		return "", nil, err
	}
	ips, err := brokerAddresses(parsed.Hostname(), allowInternal)
	if err != nil {
		return "", nil, err
	}
	resolved := make([]string, 0, len(ips))
	seen := make(map[string]struct{}, len(ips))
	for _, ip := range ips {
		if isPrivateIP(ip) && !allowInternal {
			return "", nil, errors.New("broker destination resolves to a private address")
		}
		value := ip.String()
		if _, ok := seen[value]; !ok {
			seen[value] = struct{}{}
			resolved = append(resolved, value)
		}
	}
	return strings.TrimRight(parsed.String(), "/"), resolved, nil
}

func brokerOriginURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("broker target must be an absolute http(s) origin without embedded credentials")
	}
	if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("broker target must contain only an origin")
	}
	return parsed, nil
}

func brokerAddresses(host string, allowInternal bool) ([]net.IP, error) {
	var err error
	if host == "" {
		return nil, errors.New("broker target must contain a hostname")
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		if !allowInternal {
			return nil, errors.New("internal broker destinations require explicit policy")
		}
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		ips, err = net.LookupIP(host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("broker destination could not be resolved")
		}
	}
	return ips, nil
}

func splitResolvedIPs(raw string) []string {
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" && net.ParseIP(value) != nil {
			result = append(result, value)
		}
	}
	return result
}

func isPrivateIP(ip net.IP) bool {
	return !ip.IsGlobalUnicast() || ip.IsPrivate()
}

func (p *PasswordManager) brokerOperation(ctx context.Context, workspace, actor, sessionID, token string, input brokerOperationInput) (brokerOperationResponse, error) {
	session, grant, err := p.authorizeBroker(ctx, workspace, actor, sessionID, token)
	if err != nil {
		return brokerOperationResponse{}, err
	}
	request, err := input.request(ctx, session.Origin)
	if err != nil {
		return brokerOperationResponse{}, err
	}
	secret, err := p.brokerSecret(ctx, workspace, session.ItemID, session.Origin)
	if err != nil {
		return brokerOperationResponse{}, err
	}
	if grant.Rolling || grant.CreatedBy == "access-rule" {
		if err := p.consumeGrantUse(ctx, workspace, grant.ID); err != nil {
			return brokerOperationResponse{}, errAccessDenied
		}
	}
	request.Header.Set("Authorization", "Bearer "+secret)
	transport := &http.Transport{
		Proxy:       nil,
		DialContext: pinnedBrokerDialer(session.ResolvedIPs),
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return errors.New("broker redirects are not allowed") }}
	// A provider can bill the request even if the response never reaches us.
	if err := p.reserveKeyUse(ctx, workspace, session.ItemID, time.Now()); err != nil {
		p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, ItemID: session.ItemID, Action: "key.limit", Outcome: "denied", Detail: "could not reserve the maximum request cost"})
		return brokerOperationResponse{}, err
	}
	response, err := client.Do(request)
	if err != nil {
		return brokerOperationResponse{}, fmt.Errorf("broker request failed: %w", err)
	}
	result, err := projectBrokerResponse(response, secret)
	if err != nil {
		return brokerOperationResponse{}, err
	}
	p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "broker.operation", ItemID: session.ItemID, Outcome: "success", Detail: fmt.Sprintf("%s %s -> %d", request.Method, input.Path, response.StatusCode)})
	return result, nil
}

func (p *PasswordManager) authorizeBroker(ctx context.Context, workspace, actor, sessionID, token string) (brokerSession, grantRecord, error) {
	session, err := p.brokerSessionFor(ctx, workspace, actor, token)
	if err != nil {
		return brokerSession{}, grantRecord{}, err
	}
	if session.ID != sessionID {
		return brokerSession{}, grantRecord{}, errAccessDenied
	}
	if err := p.claimBrokerSession(ctx, session); err != nil {
		return brokerSession{}, grantRecord{}, err
	}
	grant, err := p.getGrant(ctx, workspace, session.GrantID)
	if err != nil || !p.grantAllows(ctx, grant, actor, session.ItemID, "use", time.Now().UTC()) {
		return brokerSession{}, grantRecord{}, errAccessDenied
	}
	return session, grant, nil
}

func (input brokerOperationInput) destination(origin string) (string, string, error) {
	method := strings.ToUpper(strings.TrimSpace(input.Method))
	switch method {
	case http.MethodGet, http.MethodHead:
	default:
		return "", "", errors.New("unsupported broker method: only read-only GET or HEAD requests are permitted")
	}
	if input.Path == "" || !strings.HasPrefix(input.Path, "/") || strings.Contains(input.Path, "//") || strings.Contains(input.Path, "..") {
		return "", "", errors.New("broker path must be a normalized relative path")
	}
	parsed, err := url.Parse(origin + input.Path)
	originURL, originErr := url.Parse(origin)
	if err != nil || originErr != nil || parsed.Scheme != originURL.Scheme || parsed.Host != originURL.Host {
		return "", "", errors.New("broker path escapes the approved origin")
	}
	return method, parsed.String(), nil
}

func (input brokerOperationInput) request(ctx context.Context, origin string) (*http.Request, error) {
	method, destination, err := input.destination(origin)
	if err != nil {
		return nil, err
	}
	body := strings.NewReader(input.Body)
	if len(input.Body) > 64*1024 {
		return nil, errors.New("broker request body exceeds 64 KiB")
	}
	request, err := http.NewRequestWithContext(ctx, method, destination, body)
	if err != nil {
		return nil, err
	}
	for name, value := range input.Headers {
		if strings.EqualFold(name, "authorization") || strings.EqualFold(name, "cookie") || strings.EqualFold(name, "host") {
			return nil, errors.New("authorization, cookie, and host headers are broker-controlled")
		}
		if !brokerHeaderAllowed(name) {
			return nil, errors.New("invalid broker header: header is not permitted")
		}
		request.Header.Set(name, value)
	}
	return request, nil
}

func projectBrokerResponse(response *http.Response, secret string) (brokerOperationResponse, error) {
	defer response.Body.Close()
	limited := io.LimitReader(response.Body, 128*1024+1)
	responseBody, err := io.ReadAll(limited)
	if err != nil {
		return brokerOperationResponse{}, err
	}
	truncated := len(responseBody) > 128*1024
	if truncated {
		responseBody = responseBody[:128*1024]
	}
	projected := redactBrokerResponse(string(responseBody), secret)
	return brokerOperationResponse{Status: response.StatusCode, Headers: map[string]string{"content-type": response.Header.Get("Content-Type"), "request-id": response.Header.Get("X-Request-ID")}, Body: projected, BodyTruncated: truncated, Projection: "bounded_redacted_response"}, nil
}

func (p *PasswordManager) claimBrokerSession(ctx context.Context, session brokerSession) error {
	if !session.OneUse {
		return nil
	}
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		current, ok := p.brokers[session.ID]
		if !ok || current.Status != "active" || current.UseCount != 0 {
			return errAccessDenied
		}
		current.UseCount = 1
		p.brokers[session.ID] = current
		return nil
	}
	result, err := p.db.ExecContext(ctx, `UPDATE pm_broker_sessions SET use_count=use_count+1 WHERE id=$1 AND status='active' AND one_use=TRUE AND use_count=0 AND expires_at > CURRENT_TIMESTAMP`, session.ID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errAccessDenied
	}
	return nil
}

func brokerHeaderAllowed(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "accept", "content-type", "user-agent", "x-request-id", "if-none-match", "if-match":
		return true
	default:
		return false
	}
}

func redactBrokerResponse(body, secret string) string {
	if secret == "" {
		return body
	}
	values := []string{secret, url.QueryEscape(secret)}
	if encoded := base64.StdEncoding.EncodeToString([]byte(secret)); encoded != secret {
		values = append(values, encoded)
	}
	if encoded := base64.RawStdEncoding.EncodeToString([]byte(secret)); encoded != secret {
		values = append(values, encoded)
	}
	for _, value := range values {
		body = strings.ReplaceAll(body, value, "[REDACTED]")
	}
	return body
}

func pinnedBrokerDialer(ips []string) func(context.Context, string, string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil || port == "" {
			return nil, errors.New("broker destination has no valid port")
		}
		if len(ips) == 0 {
			return nil, errors.New("broker destination has no pinned addresses")
		}
		var lastErr error
		for _, rawIP := range ips {
			ip := net.ParseIP(rawIP)
			if ip == nil {
				continue
			}
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errors.New("broker destination has no valid pinned addresses")
	}
}
