package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

var purchaseID = regexp.MustCompile("^pi_[a-zA-Z0-9]{1,128}$")
var usd = regexp.MustCompile("^[0-9]{1,12}([.][0-9]{1,2})?$")

type purchase struct {
	ID, Status string
	Credits    string `json:"credit_amount_usd"`
	Fee        string `json:"platform_fee_usd"`
	Total      string `json:"total_charged_usd"`
}

func purchaseStatus(args []string) error {
	if len(args) != 1 || !purchaseID.MatchString(args[0]) {
		return errors.New("supply one OpenRouter purchase ID (pi_...)")
	}
	key, err := readBillingKey()
	if err != nil {
		return err
	}
	return checkPurchase(args[0], key, nil, os.Stdout)
}

func readBillingKey() (string, error) {
	if info, err := os.Stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return "", errors.New("pipe a billing-only management key through stdin")
	}
	key, err := io.ReadAll(io.LimitReader(os.Stdin, 4097))
	if err != nil || len(key) > 4096 {
		return "", errors.New("cannot read billing key")
	}
	value := strings.TrimSpace(string(key))
	if value == "" || strings.ContainsAny(value, " \r\n\t") {
		return "", errors.New("invalid billing key")
	}
	return value, nil
}

func checkPurchase(id, key string, transport http.RoundTripper, out io.Writer) error {
	if !purchaseID.MatchString(id) || key == "" || strings.ContainsAny(key, " \r\n\t") {
		return errors.New("invalid purchase ID or billing key")
	}
	client := http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest("GET", "https://openrouter.ai/api/v1/credits/purchases/"+id, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", key)
	res, err := client.Do(req)
	if err != nil {
		return errors.New("purchase check unavailable, do not repay")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("purchase check returned HTTP %d, do not repay", res.StatusCode)
	}
	var reply struct{ Data purchase }
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(raw) > 65536 || json.Unmarshal(raw, &reply) != nil {
		return errors.New("invalid purchase response")
	}
	p := reply.Data
	if p.ID != id || !usd.MatchString(p.Credits) || !usd.MatchString(p.Fee) || !usd.MatchString(p.Total) {
		return errors.New("unverified purchase details")
	}
	switch p.Status {
	case "credited":
		_, err = fmt.Fprintf(out, "%s credited · USD %s credits + %s fee · USD %s total\n", id, p.Credits, p.Fee, p.Total)
		return err
	case "processing", "awaiting_payment":
		return fmt.Errorf("%s %s, check again in 10 seconds without paying again", id, p.Status)
	case "failed":
		return fmt.Errorf("%s failed, check wallet activity and contact support before retrying", id)
	default:
		return errors.New("unknown purchase state, do not repay")
	}
}
