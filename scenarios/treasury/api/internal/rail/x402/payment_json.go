package x402

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

// Keep every number exact and refuse duplicate keys (including escaped and
// case-folded aliases) before interpreting any signature or settlement.
func paymentObject(raw []byte) (map[string]any, error) {
	if !utf8.Valid(raw) {
		return nil, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := readPaymentValue(decoder, 0)
	object, ok := value.(map[string]any)
	if err != nil || !ok {
		return nil, ErrInvalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrInvalid
	}
	return object, nil
}

func readPaymentValue(d *json.Decoder, depth int) (any, error) {
	if depth > 32 {
		return nil, ErrInvalid
	}
	value, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch value {
	case json.Delim('{'):
		fields := make(map[string]any)
		seen := make(map[string]bool)
		for d.More() {
			token, err := d.Token()
			name, ok := token.(string)
			folded := strings.ToUpper(name)
			if err != nil || !ok || seen[folded] {
				return nil, ErrInvalid
			}
			seen[folded] = true
			fields[name], err = readPaymentValue(d, depth+1)
			if err != nil {
				return nil, err
			}
		}
		value = fields
	case json.Delim('['):
		values := []any{}
		for d.More() {
			item, err := readPaymentValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			values = append(values, item)
		}
		value = values
	default:
		return value, nil
	}
	_, err = d.Token()
	return value, err
}

type inboundPayment struct {
	payload, expected    json.RawMessage
	digest, nonce, payer string
}

// Bind both initial verification and recovery to the exact declared terms.
// The facilitator still owns signature verification and settlement.
func decodeInboundPayment(header string, price Price) (inboundPayment, error) {
	var p inboundPayment
	if len(header) > base64.StdEncoding.EncodedLen(maxResponseBytes) {
		return p, ErrInvalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(header)
	if err != nil || len(raw) == 0 || len(raw) > maxResponseBytes || base64.StdEncoding.EncodeToString(raw) != header {
		return p, fmt.Errorf("%w: Payment-Signature is not bounded base64 JSON", ErrInvalid)
	}
	envelope, err := paymentObject(raw)
	if err != nil || envelope["x402Version"] != json.Number("2") {
		return p, fmt.Errorf("%w: Payment-Signature must be an unambiguous x402 v2 object", ErrInvalid)
	}
	p.expected, err = priceRequirement(price)
	if err != nil {
		return p, err
	}
	expected, err := paymentObject(p.expected)
	if err != nil || !reflect.DeepEqual(envelope["accepted"], expected) {
		return p, fmt.Errorf("%w: signed accepted requirements do not match the declared price", ErrInvalid)
	}
	payload, _ := envelope["payload"].(map[string]any)
	authorization, _ := payload["authorization"].(map[string]any)
	p.nonce, _ = authorization["nonce"].(string)
	if len(p.nonce) != 66 || !strings.HasPrefix(p.nonce, "0x") {
		return p, fmt.Errorf("%w: an exact EIP-3009 bytes32 nonce is required", ErrInvalid)
	}
	if _, err := hex.DecodeString(p.nonce[2:]); err != nil {
		return p, fmt.Errorf("%w: malformed EIP-3009 nonce", ErrInvalid)
	}
	if price.deferredResource != "" {
		resource, _ := envelope["resource"].(map[string]any)
		target, _ := resource["url"].(string)
		if target != price.ResourceURL || (!x402order.ValidResource(target) && !x402order.HostedResource(target)) {
			return p, fmt.Errorf("%w: unexpected service-order payment resource", ErrBindingConflict)
		}
		p.payer, _ = authorization["from"].(string)
		recipient, _ := authorization["to"].(string)
		if !isEVMAddress(p.payer) || !strings.EqualFold(recipient, price.PayTo) || authorization["value"] != price.Amount {
			return p, fmt.Errorf("%w: payment authorization does not match service terms", ErrBindingConflict)
		}
	}
	digest := sha256.Sum256(raw)
	p.payload = raw
	p.digest = "sha256:" + hex.EncodeToString(digest[:])
	return p, nil
}

// A second identity independent of the envelope bytes prevents a verified
// payer's nonce from being recycled via another resource or immediate route.
func (p inboundPayment) nonceClaim(price Price, payer string) (string, error) {
	if p.payer != "" && !strings.EqualFold(p.payer, payer) {
		return "", fmt.Errorf("%w: facilitator verified a different payer", ErrBindingConflict)
	}
	identity, _ := json.Marshal([]string{price.Network, strings.ToLower(strings.TrimSpace(price.Asset)), strings.ToLower(strings.TrimSpace(payer)), strings.ToLower(p.nonce)})
	sum := sha256.Sum256(identity)
	return "eip3009:" + hex.EncodeToString(sum[:]), nil
}

func jsonEqual(left, right []byte) bool {
	a, err := paymentObject(left)
	if err != nil {
		return false
	}
	b, err := paymentObject(right)
	return err == nil && reflect.DeepEqual(a, b)
}

func facilitatorFields(body []byte, result string) (map[string]any, bool, error) {
	obj, err := paymentObject(body)
	outcome, ok := obj[result].(bool)
	if err != nil || !ok {
		return nil, false, errors.New("facilitator omitted an unambiguous payment outcome")
	}
	return obj, outcome, nil
}
