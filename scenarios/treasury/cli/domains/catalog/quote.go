package catalog

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var orderID = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
var quoteUSD = regexp.MustCompile(`^[1-9][0-9]{1,10}\.[0-9]{2}$`)

func quoteCommand(args []string) error {
	if len(args) != 2 || !quoteUSD.MatchString(args[0]) || !orderID.MatchString(args[1]) {
		return errors.New("supply at least 10.00 USD with two decimal places and a unique order UUID")
	}
	key, err := readBillingKey()
	if err != nil {
		return err
	}
	return quoteOrder(args[0], args[1], key, nil, os.Stdout)
}

// Dispatch only the unpaid leg. No wallet access or credential replay.
func quoteOrder(amount, id, key string, transport http.RoundTripper, out io.Writer) error {
	client := http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := json.Marshal(map[string]string{"credit_amount_usd": amount})
	req, err := http.NewRequest(http.MethodPost, "https://openrouter.ai/api/v1/credits/purchases", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", id)
	res, err := client.Do(req)
	if err != nil {
		return errors.New("quote unavailable, keep the same order UUID and amount")
	}
	defer res.Body.Close()
	responseBody, readErr := io.ReadAll(io.LimitReader(res.Body, 4097))
	providerMessage := ""
	if readErr == nil && len(responseBody) <= 4096 {
		var reply struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(responseBody, &reply) == nil {
			providerMessage = strings.TrimSpace(reply.Error.Message)
			if len(providerMessage) > 180 {
				providerMessage = providerMessage[:180]
			}
		}
	}
	if res.StatusCode == 404 {
		if providerMessage != "" {
			return fmt.Errorf("HTTP 404: OpenRouter credit purchase unavailable (%q). Check account eligibility or the billing key", providerMessage)
		}
		return errors.New("HTTP 404: OpenRouter credit purchases unavailable for this account. Check account eligibility or the billing key")
	}
	if res.StatusCode != 402 {
		return fmt.Errorf("no quote (HTTP %d), check purchase history before retrying", res.StatusCode)
	}
	count := 0
	for _, h := range res.Header.Values("WWW-Authenticate") {
		for _, part := range strings.Split(h, ", Payment ") {
			q, ok := tempoQuote(strings.TrimPrefix(part, "Payment "), time.Now())
			if ok {
				if _, err = fmt.Fprintf(out, "Order %s · USD %s credits · %s · unpaid\n", id, amount, q); err != nil {
					return err
				}
				count++
			}
		}
	}
	if count == 0 {
		return errors.New("no recognized unexpired Tempo charge, do not fund")
	}
	return nil
}

var parameter = regexp.MustCompile(`^([A-Za-z0-9_-]+)="([^"\\]*)"(?:,\s*|$)`)

func tempoQuote(header string, now time.Time) (string, bool) {
	fields := map[string]string{}
	for header != "" {
		m := parameter.FindStringSubmatch(header)
		if m == nil {
			return "", false
		}
		if _, dup := fields[m[1]]; dup {
			return "", false
		}
		fields[m[1]] = m[2]
		header = header[len(m[0]):]
	}
	expiry, err := time.Parse(time.RFC3339, fields["expires"])
	if err != nil || !expiry.After(now) || fields["method"] != "tempo" || fields["intent"] != "charge" || fields["id"] == "" || fields["realm"] != "openrouter.ai" {
		return "", false
	}
	data, err := base64.RawURLEncoding.DecodeString(fields["request"])
	var request struct {
		Amount, Currency string
		MethodDetails    struct{ ChainID int }
	}
	if err != nil || json.Unmarshal(data, &request) != nil || request.MethodDetails.ChainID != 4217 {
		return "", false
	}
	token := map[string]string{"0x20c0000000000000000000006a37da5c996874be": "OUSD", "0x20c000000000000000000000b9537d11c60e8b50": "USDC.e"}[strings.ToLower(request.Currency)]
	atoms, err := strconv.ParseUint(request.Amount, 10, 64)
	if err != nil || atoms == 0 || token == "" {
		return "", false
	}
	return fmt.Sprintf("%d.%06d %s on Tempo · expires %s", atoms/1000000, atoms%1000000, token, expiry.UTC().Format(time.RFC3339)), true
}
