// Package x402order binds Treasury and LPBS to a single exact-payment
// resource. The loopback rehearsal and approved HTTPS offer are disjoint.
package x402order

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/url"
	"regexp"
	"strings"
)

const (
	Network    = "eip155:8453"
	Decimals   = 6
	OrdersPath = "/api/v1/service-orders"
	ModeHeader = "X-Vrooli-X402-Order-Mode"
	BaseUSDC   = "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913"
)

func PostingBasis(production bool) string {
	if production {
		return "authoritative"
	}
	return "derived"
}

func Mode(production bool) string {
	if production {
		return "production"
	}
	return "local-fork"
}

var publicHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?[.])+[a-z]{2,63}$`)

func HostedResource(value string) bool {
	host := strings.TrimSuffix(strings.TrimPrefix(value, "https://"), OrdersPath)
	return len(host) <= 253 && publicHost.MatchString(host) && !strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".local") && value == "https://"+host+OrdersPath
}

func ValidResource(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != OrdersPath || u.RawPath != "" || u.String() != value {
		return false
	}
	return net.ParseIP(u.Hostname()).IsLoopback()
}

// ValidateChallenge accepts the single, canonical v2 option emitted by
// Treasury for this rehearsal. The token has six decimals and USD has two.
// Keep the full integer conversion even for amounts above 2^53.
func ValidateChallenge(value string, amountMinor int64, currency string) error {
	return validateChallenge(value, amountMinor, currency, "")
}

func ValidateHostedChallenge(value string, amountMinor int64, currency, resource string) error {
	if !HostedResource(resource) {
		return errors.New("approved HTTPS order resource required")
	}
	return validateChallenge(value, amountMinor, currency, resource)
}

func validateChallenge(value string, amountMinor int64, currency, hosted string) error {
	invalid := errors.New("Treasury challenge does not match the USD service order")
	if len(value) > 64<<10 || amountMinor <= 0 || currency != "USD" {
		return invalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != value {
		return invalid
	}
	var challenge struct {
		Accepts []struct {
			Amount string `json:"amount"`
			Asset  string `json:"asset"`
			Extra  struct {
				Method  string `json:"assetTransferMethod"`
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"extra"`
			Timeout uint64 `json:"maxTimeoutSeconds"`
			Network string `json:"network"`
			PayTo   string `json:"payTo"`
			Scheme  string `json:"scheme"`
		} `json:"accepts"`
		Extensions struct{} `json:"extensions"`
		Resource   struct {
			Description string `json:"description"`
			MIME        string `json:"mimeType"`
			URL         string `json:"url"`
		} `json:"resource"`
		Version int `json:"x402Version"`
	}
	if json.Unmarshal(raw, &challenge) != nil || challenge.Version != 2 || len(challenge.Accepts) != 1 || challenge.Resource.MIME != "application/json" {
		return invalid
	}
	// Treasury's generated map keys are sorted. Matching those bytes also
	// rejects duplicate fields, conflicting casing, and unreviewed extensions.
	canonical, err := json.Marshal(challenge)
	if err != nil || !bytes.Equal(raw, canonical) {
		return invalid
	}
	method := challenge.Accepts[0]
	if hosted == "" {
		if !ValidResource(challenge.Resource.URL) {
			return invalid
		}
	} else if challenge.Resource.URL != hosted || !strings.EqualFold(method.Asset, BaseUSDC) || strings.EqualFold(method.PayTo, BaseUSDC) {
		return invalid
	}
	want := new(big.Int).Mul(big.NewInt(amountMinor), big.NewInt(10_000))
	if method.Amount != want.String() || method.Scheme != "exact" || method.Network != Network || method.Timeout == 0 ||
		!address(method.Asset) || !address(method.PayTo) || method.Extra.Method != "eip3009" || method.Extra.Name != "USD Coin" || method.Extra.Version != "2" {
		return invalid
	}
	return nil
}

func address(value string) bool {
	if len(value) != 42 || !strings.HasPrefix(value, "0x") {
		return false
	}
	raw, err := hex.DecodeString(value[2:])
	return err == nil && !bytes.Equal(raw, make([]byte, 20))
}

// TransactionHash reports whether a receipt identifies one Base transaction.
// New settlements use lowercase at rest, while historical receipts keep their
// original spelling for exact external ID lookup.
func TransactionHash(value string) bool {
	if len(value) != 66 || !strings.HasPrefix(value, "0x") || strings.Trim(value[2:], "0") == "" {
		return false
	}
	_, err := hex.DecodeString(value[2:])
	return err == nil
}

// CanonicalTransactionHash checks the exact spelling used for a new seller posting.
func CanonicalTransactionHash(value string) bool {
	return TransactionHash(value) && value == strings.ToLower(value)
}

// SettlementHeader encodes the single supported sandbox settlement, with the
// exact atomic amount from the same USD terms validated at challenge time.
func SettlementHeader(transaction, payer, network string, amountMinor int64, currency string) (string, error) {
	if !CanonicalTransactionHash(transaction) || !address(payer) || network != Network || amountMinor <= 0 || currency != "USD" {
		return "", errors.New("invalid x402 service-order settlement")
	}
	receipt, err := json.Marshal(map[string]any{
		"success": true, "payer": payer, "transaction": transaction, "network": network,
		"amount": new(big.Int).Mul(big.NewInt(amountMinor), big.NewInt(10_000)).String(),
	})
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(receipt), nil
}

// MatchesResource is a transport check in addition to Treasury's strict
// envelope validation. A second loopback service is still a different origin.
func MatchesResource(header, target string) bool {
	if len(header) > 64<<10 || (!ValidResource(target) && !HostedResource(target)) {
		return false
	}
	var envelope struct {
		Resource struct {
			URL string `json:"url"`
		} `json:"resource"`
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(header)
	return err == nil && json.Unmarshal(raw, &envelope) == nil && envelope.Resource.URL == target
}

// RefusalHeader carries no new payment challenge. A broadcast in progress
// must name its original transaction, even before it confirms.
func RefusalHeader(reason, transaction string) (string, error) {
	switch reason {
	case "settlement_pending":
		if !CanonicalTransactionHash(transaction) {
			return "", errors.New("pending settlement requires its broadcast")
		}
	case "invalid_payload", "invalid_transaction_state":
		if transaction != "" {
			return "", errors.New("a known broadcast cannot be refused as unpaid")
		}
	default:
		return "", errors.New("unsupported service order payment refusal")
	}
	data, err := json.Marshal(map[string]any{"success": false, "errorReason": reason, "transaction": transaction, "network": Network})
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}
