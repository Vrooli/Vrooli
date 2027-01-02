package x402order

import (
	"encoding/base64"
	"strings"
	"testing"
)

const staged = `{"accepts":[{"amount":"1000000","asset":"0x2222222222222222222222222222222222222222","extra":{"assetTransferMethod":"eip3009","name":"USD Coin","version":"2"},"maxTimeoutSeconds":300,"network":"eip155:8453","payTo":"0x3333333333333333333333333333333333333333","scheme":"exact"}],"extensions":{},"resource":{"description":"local order","mimeType":"application/json","url":"http://127.0.0.1:4040/api/v1/service-orders"},"x402Version":2}`

func TestStagedChallengeBindsExactTermsAndLocalResource(t *testing.T) {
	encode := func(raw string) string { return base64.StdEncoding.EncodeToString([]byte(raw)) }
	if err := ValidateChallenge(encode(staged), 100, "USD"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateChallenge(encode(staged), 99, "USD"); err == nil {
		t.Fatal("wrong quoted amount")
	}
	if err := ValidateChallenge(encode(staged), 100, "EUR"); err == nil {
		t.Fatal("wrong currency")
	}
	for _, tc := range []struct{ from, to string }{
		{"1000000", "1"}, {"1000000", "01000000"}, {"eip155:8453", "eip155:1"}, {"eip3009", "permit2"}, {"USD Coin", "other"},
		{"3333333333333333333333333333333333333333", "0000000000000000000000000000000000000000"}, {"payTo", "payto"},
		{"127.0.0.1", "127.0.0.1.example"}, {"http://", "http://user@"}, {"service-orders", "service-orders?x=1"}, {"service-orders", "service-orders%2f"},
		{"300,", "0,"}, {`"amount":`, `"amount":"2","amount":`}, {`"extensions":{}`, `"extensions":{"other":"unreviewed"}`},
	} {
		raw := strings.Replace(staged, tc.from, tc.to, 1)
		if raw == staged || ValidateChallenge(encode(raw), 100, "USD") == nil {
			t.Errorf("challenge accepted change %q to %q", tc.from, tc.to)
		}
	}
}

func TestTransactionHashUsesOneSellerIdentity(t *testing.T) {
	lower := "0x" + strings.Repeat("af", 32)
	mixed := "0x" + strings.Repeat("aF", 32)
	if !TransactionHash(lower) || !CanonicalTransactionHash(lower) || !TransactionHash(mixed) || CanonicalTransactionHash(mixed) {
		t.Fatal("receipt reads may retain historical spelling, new seller identities must be lowercase")
	}
	for _, invalid := range []string{"", "0xtruncated", " " + lower, lower + "0", lower[2:], lower[:65] + "g"} {
		if TransactionHash(invalid) || CanonicalTransactionHash(invalid) {
			t.Errorf("accepted malformed transaction %q", invalid)
		}
	}
}

func TestSettlementAndRefusalHeadersPreserveAtomicAmountAndBroadcast(t *testing.T) {
	tx := "0x" + strings.Repeat("c", 64)
	payer := "0x" + strings.Repeat("4", 40)
	header, err := SettlementHeader(tx, payer, Network, 100, "USD")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(header)
	if err != nil || !strings.Contains(string(decoded), `"amount":"1000000"`) || !strings.Contains(string(decoded), tx) {
		t.Fatal("wrong settlement amount or transaction")
	}
	for _, bad := range []string{"", "0x" + strings.Repeat("0", 64), strings.ToUpper(tx), "0x123"} {
		if _, err := SettlementHeader(bad, payer, Network, 100, "USD"); err == nil {
			t.Fatal("confirmed an invalid transaction")
		}
		if _, err := RefusalHeader("settlement_pending", bad); err == nil {
			t.Fatal("lost the original broadcast identity")
		}
	}
	if _, err := RefusalHeader("settlement_pending", tx); err != nil {
		t.Fatal(err)
	}
	if _, err := RefusalHeader("invalid_payload", tx); err == nil {
		t.Fatal("known transaction reported as unpaid")
	}
}
