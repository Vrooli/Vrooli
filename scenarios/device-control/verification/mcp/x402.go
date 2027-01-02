package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

var invalidPayment = errors.New("x402 terms do not match the approved purchase")

type paymentRequired string

func (paymentRequired) Error() string { return "x402 payment required" }

// The host plan and the wallet handoff contain objects and scalar fields
// only. Require distinct canonical keys at every level, regardless of order.
func exactJSON(raw []byte, dst any) error {
	if !utf8.Valid(raw) || strict(raw, dst) != nil {
		return invalidPayment
	}
	encoded, err := json.Marshal(dst)
	if err != nil {
		return invalidPayment
	}
	parse := func(b []byte) (any, error) {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		return exactValue(d, 0)
	}
	got, err := parse(raw)
	if err != nil {
		return err
	}
	want, err := parse(encoded)
	if err != nil || !reflect.DeepEqual(got, want) {
		return invalidPayment
	}
	return nil
}

func exactValue(d *json.Decoder, depth int) (any, error) {
	token, err := d.Token()
	if err != nil || token == nil || token == json.Delim('[') || depth > 6 {
		return nil, invalidPayment
	}
	if token != json.Delim('{') {
		return token, nil
	}
	m := object{}
	for d.More() {
		k, err := d.Token()
		key, ok := k.(string)
		if err != nil || !ok || m[key] != nil {
			return nil, invalidPayment
		}
		m[key], err = exactValue(d, depth+1)
		if err != nil {
			return nil, err
		}
	}
	_, err = d.Token()
	return m, err
}

func hexValue(s string, size int) bool {
	if len(s) != 2+2*size || !strings.HasPrefix(s, "0x") || strings.Trim(s[2:], "0") == "" {
		return false
	}
	_, err := hex.DecodeString(s[2:])
	return err == nil
}

func evmAddress(s string) bool {
	return hexValue(s, 20) && !strings.EqualFold(s, x402order.BaseUSDC)
}

type option struct {
	Scheme  string            `json:"scheme"`
	Network string            `json:"network"`
	Amount  string            `json:"amount"`
	Asset   string            `json:"asset"`
	PayTo   string            `json:"payTo"`
	Timeout uint64            `json:"maxTimeoutSeconds"`
	Extra   map[string]string `json:"extra"`
}

type challenge struct {
	Resource map[string]string `json:"resource"`
	Accepts  []option          `json:"accepts"`
}

const minimumLife = contract.MaxExecution + 15*time.Second

func (q walletRequest) requirements() (challenge, error) {
	var c challenge
	if x402order.ValidateHostedChallenge(q.Required, q.Amount, q.Currency, q.Resource) != nil {
		return c, invalidPayment
	}
	raw, _ := base64.StdEncoding.DecodeString(q.Required)
	if json.Unmarshal(raw, &c) != nil || len(c.Accepts) != 1 || !strings.EqualFold(c.Accepts[0].PayTo, q.PayTo) || c.Accepts[0].Timeout < uint64(minimumLife/time.Second) {
		return c, invalidPayment
	}
	return c, nil
}

// The caller's wallet signs. Treasury's facilitator verifies the signature.
// Before sending it, independently match the exact resource, CAIP network,
// asset, EIP-3009 parameters, validity window, recipient and payer.
func (q walletRequest) accepts(value string, now time.Time) bool {
	c, err := q.requirements()
	if err != nil {
		return false
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != value {
		return false
	}
	var signed struct {
		Version    int               `json:"x402Version"`
		Resource   map[string]string `json:"resource"`
		Accepted   option            `json:"accepted"`
		Extensions *struct{}         `json:"extensions,omitempty"`
		Payload    struct {
			Signature     string `json:"signature"`
			Authorization struct {
				From   string `json:"from"`
				To     string `json:"to"`
				Value  string `json:"value"`
				Nonce  string `json:"nonce"`
				After  string `json:"validAfter"`
				Before string `json:"validBefore"`
			} `json:"authorization"`
		} `json:"payload"`
	}
	if exactJSON(raw, &signed) != nil || signed.Version != 2 || !reflect.DeepEqual(signed.Resource, c.Resource) || !reflect.DeepEqual(signed.Accepted, c.Accepts[0]) || !hexValue(signed.Payload.Signature, 65) {
		return false
	}
	auth := signed.Payload.Authorization
	start, e1 := strconv.ParseInt(auth.After, 10, 64)
	end, e2 := strconv.ParseInt(auth.Before, 10, 64)
	return e1 == nil && e2 == nil && strconv.FormatInt(start, 10) == auth.After && strconv.FormatInt(end, 10) == auth.Before &&
		start >= 0 && start < now.Unix() && end > now.Add(minimumLife).Unix() && uint64(end-now.Unix()) <= signed.Accepted.Timeout &&
		strings.EqualFold(auth.From, q.Payer) && strings.EqualFold(auth.To, q.PayTo) && auth.Value == signed.Accepted.Amount && hexValue(auth.Nonce, 32)
}

func (a *adapter) confirmPayment(o order, headers http.Header) error {
	if !a.remote {
		return nil
	}
	values := headers.Values("Payment-Response")
	if o.State != "ledger_pending" && o.State != "reconciled" {
		if len(values) != 0 || o.Transaction != "" {
			return invalidPayment
		}
		return nil
	}
	if len(values) != 1 || o.ExternalID != "treasury-x402-inflow:"+o.Transaction ||
		o.State == "reconciled" && (o.Posting == "" || o.Receipt == "") {
		return invalidPayment
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(values[0])
	var response struct {
		Payer string `json:"payer"`
	}
	if err != nil || json.Unmarshal(raw, &response) != nil || a.purchase != nil && !strings.EqualFold(a.purchase.Payer, response.Payer) {
		return invalidPayment
	}
	expected, err := x402order.SettlementHeader(o.Transaction, response.Payer, x402order.Network, o.Amount, o.Currency)
	if err != nil || values[0] != expected {
		return invalidPayment
	}
	return nil
}
