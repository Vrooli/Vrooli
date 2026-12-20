package catalog

import (
	"strings"
	"testing"
)

func TestTempoOffers(t *testing.T) {
	const token = "0x1111111111111111111111111111111111111111"
	data := `{"paths":{"/credits/purchases":{"post":{"x-payment-info":{"offers":[{"method":"tempo","intent":"charge","currency":"` + token + `"}]}}}}}`
	if got, err := tempoOffers(strings.NewReader(data)); err != nil || len(got) != 1 || got[0] != token {
		t.Fatal(got, err)
	}
	for _, s := range []string{"tempo", "charge", token, "/credits/purchases"} {
		if _, err := tempoOffers(strings.NewReader(strings.Replace(data, s, "other", 1))); err == nil {
			t.Fatal(s)
		}
	}
}
