package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"regexp"
	"strings"
	"time"
)

var orderUUID = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

func Preview(ctx context.Context, id, key string, now func() time.Time) error {
	return New("", now).preview(ctx, id, key)
}
func (a *Adapter) preview(ctx context.Context, id, key string) error {
	if !orderUUID.MatchString(id) || key == "" {
		return errors.New("invalid order UUID or missing billing key")
	}
	res, err := a.post(ctx, id, key, "")
	if err != nil {
		return errors.New("provider unavailable")
	}
	defer res.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(res.Body, 4097))
	message := ""
	if readErr == nil && len(body) <= 4096 {
		var reply struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &reply) == nil {
			message = strings.TrimSpace(reply.Error.Message)
			if len(message) > 180 {
				message = message[:180]
			}
		}
	}
	if res.StatusCode == 404 {
		if message != "" {
			return fmt.Errorf("HTTP 404: OpenRouter credit purchase unavailable (%q). Check account eligibility or the billing key", message)
		}
		return errors.New("HTTP 404: OpenRouter credit purchases unavailable for this account. Check account eligibility or the billing key")
	}
	if res.StatusCode != 402 {
		return fmt.Errorf("provider returned HTTP %d", res.StatusCode)
	}
	if selectCharge(res.Header, a.now()) != "" {
		return nil
	}
	h := strings.Join(res.Header.Values("WWW-Authenticate"), ", ")
	return fmt.Errorf("HTTP 402, no matching offer (Tempo %t, charge %t, expected realm %t, expiry %t, request %t)", strings.Contains(h, `method="tempo"`), strings.Contains(h, `intent="charge"`), strings.Contains(h, `realm="openrouter.ai"`), strings.Contains(h, `expires="`), strings.Contains(h, `request="`))
}
