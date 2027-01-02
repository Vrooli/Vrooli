package sourcecontract

import "testing"

// Every frozen contract must still describe the source it was reviewed against.
// A failure prints both digests so re-pinning is a copy, not an investigation.
func TestFrozenContractsMatchSource(t *testing.T) {
	contracts := FrozenContracts()
	if len(contracts) == 0 {
		t.Fatal("the frozen inventory is empty")
	}
	seen := map[string]bool{}
	for _, contract := range contracts {
		if !contract.Valid() {
			t.Fatalf("contract for %q is incomplete", contract.Owner)
		}
		if seen[contract.Owner] {
			t.Fatalf("owner %q is declared twice", contract.Owner)
		}
		seen[contract.Owner] = true
		if err := Verify(contract); err != nil {
			t.Fatal(err)
		}
	}
}
