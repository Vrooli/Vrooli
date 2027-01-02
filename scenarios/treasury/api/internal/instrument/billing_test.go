package instrument

import "testing"

func TestBillingScope(t *testing.T) {
	const billing = "vrooli/treasury/openrouter-billing"
	if err := validateBillingScope("openrouter-tempo", billing, "openrouter.ai"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][3]string{{"openrouter-tempo", "other/key", "openrouter.ai"}, {"openrouter-tempo", billing, "other.example"}, {"x402", billing, "openrouter.ai"}, {"x402", "/VROOLI/treasury/openrouter-billing/", "other.example"}} {
		if validateBillingScope(tc[0], tc[1], tc[2]) == nil {
			t.Fatal("accepted incompatible credential scope")
		}
	}
}

func TestNativeScope(t *testing.T) {
	const digest = "88af34dc9b99976b0b284144c269e94df5d8658c4c556fbc427adac90c83c9a0"
	const ref = "vrooli/treasury/tempo-mpp/" + digest
	const id = "mpp-" + digest
	const party = "openrouter.mpp.tempo.xyz"
	if err := validateNativeScope("tempo-mpp", id, ref, party, "OUSD"); err != nil {
		t.Fatal(err)
	}
	for _, x := range [][5]string{{"tempo-mpp", id, ref, party, "USD"}, {"x402", id, ref, party, "USD"}, {"x402", id, "other/credential", party, "OUSD"}, {"tempo-mpp", id, ref, "other", "OUSD"}, {"tempo-mpp", id, "vrooli/treasury/openrouter-billing", party, "OUSD"}} {
		if validateNativeScope(x[0], x[1], x[2], x[3], x[4]) == nil {
			t.Fatal(x)
		}
	}
}
