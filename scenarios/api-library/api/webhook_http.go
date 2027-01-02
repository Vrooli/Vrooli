package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var errWebhookTarget = errors.New("public HTTPS callback required")

func webhookOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Fragment != "" || strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "localhost") {
		return ""
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicWebhookIP(ip) {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func publicWebhookIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range []string{"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "2001::/32", "2002::/16"} {
		if netip.MustParsePrefix(prefix).Contains(ip) {
			return false
		}
	}
	return true
}

// Check the concrete address on each new connection, including after DNS
// changes. Never forward an event or a private callback token on redirect.
func webhookClient() *http.Client {
	dialer := net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		target, err := netip.ParseAddrPort(address)
		if err != nil || !publicWebhookIP(target.Addr()) {
			return errWebhookTarget
		}
		return nil
	}}
	return &http.Client{
		Timeout:       10 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext, IdleConnTimeout: 30 * time.Second, MaxConnsPerHost: 4},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Both manual tests and production events use the same request and success
// criteria. Raw transport errors can include a private callback URL.
func (wm *WebhookManager) send(ctx context.Context, delivery WebhookDelivery) (int, error) {
	if webhookOrigin(delivery.WebhookURL) == "" {
		return 0, errWebhookTarget
	}
	payload, err := json.Marshal(delivery.Event)
	if err != nil {
		return 0, errors.New("invalid webhook payload")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, delivery.WebhookURL, bytes.NewReader(payload))
	if err != nil {
		return 0, errWebhookTarget
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Event", delivery.Event.Event)
	req.Header.Set("X-Webhook-ID", delivery.Event.ID)
	req.Header.Set("X-Webhook-Retry", strconv.Itoa(delivery.RetryCount))
	resp, err := wm.client.Do(req)
	if err != nil {
		if errors.Is(err, errWebhookTarget) {
			return 0, errWebhookTarget
		}
		return 0, errors.New("webhook delivery unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, errors.New("webhook rejected delivery")
	}
	return resp.StatusCode, nil
}
