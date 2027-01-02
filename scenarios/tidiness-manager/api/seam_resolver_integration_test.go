package main

import (
	"os"
	"reflect"
	"sort"
	"strconv"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestOwnedFileWriteCodeFactsParityAgainstRepository(t *testing.T) {
	if os.Getenv("TIDINESS_LIVE_CODE_FACTS") != "1" {
		t.Skip("set TIDINESS_LIVE_CODE_FACTS=1 to compare the live Code Facts route with local seam analysis")
	}
	root, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatal(err)
	}
	seams, err := LoadSeams(root)
	if err != nil {
		t.Fatal(err)
	}
	var candidate *Seam
	for index := range seams {
		if seams[index].ID == "owned-file-write" {
			candidate = &seams[index]
			break
		}
	}
	if candidate == nil {
		t.Fatal("owned-file-write seam not found in canonical registry")
	}
	local := *candidate
	local.Resolver = "local"
	localHits, err := ScanSeams(root, []Seam{local})
	if err != nil {
		t.Fatalf("local seam route: %v", err)
	}
	provider := *candidate
	provider.Resolver = codeFactsSeamResolver
	providerHits, err := ScanSeams(root, []Seam{provider})
	if err != nil {
		t.Fatalf("Code Facts seam route: %v", err)
	}
	localIdentity := seamHitIdentity(localHits)
	providerIdentity := seamHitIdentity(providerHits)
	t.Logf("owned-file-write parity: local=%d CodeFacts=%d", len(localHits), len(providerHits))
	if !reflect.DeepEqual(localIdentity, providerIdentity) {
		t.Fatalf("owned-file-write facts differ: local-only=%v provider-only=%v", difference(localIdentity, providerIdentity), difference(providerIdentity, localIdentity))
	}
}

// This migration candidate exercises the provider's structural symbols family,
// which uses the Go extractor's structural profile instead of full semantic
// call/reference resolution. It remains opt-in because a cold Code Facts graph
// build is provider-owned work and may be expensive on the shared tree.
func TestPrivateBinderCodeFactsSymbolParityAgainstRepository(t *testing.T) {
	if os.Getenv("TIDINESS_LIVE_CODE_FACTS") != "1" {
		t.Skip("set TIDINESS_LIVE_CODE_FACTS=1 to compare live Code Facts symbols with local seam analysis")
	}
	root, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatal(err)
	}
	seams, err := LoadSeams(root)
	if err != nil {
		t.Fatal(err)
	}
	var candidate *Seam
	for index := range seams {
		if seams[index].ID == "private-binder-dialects" {
			candidate = &seams[index]
			break
		}
	}
	if candidate == nil {
		t.Fatal("private-binder-dialects seam not found in canonical registry")
	}
	local := *candidate
	local.Resolver = "local"
	localHits, err := ScanSeams(root, []Seam{local})
	if err != nil {
		t.Fatalf("local seam route: %v", err)
	}
	provider := *candidate
	provider.Resolver = codeFactsSeamResolver
	providerHits, err := ScanSeams(root, []Seam{provider})
	if err != nil {
		t.Fatalf("Code Facts symbol route: %v", err)
	}
	localIdentity := seamHitIdentity(localHits)
	providerIdentity := seamHitIdentity(providerHits)
	t.Logf("private-binder-dialects symbol parity: local=%d CodeFacts=%d", len(localHits), len(providerHits))
	if !reflect.DeepEqual(localIdentity, providerIdentity) {
		t.Fatalf("private-binder-dialects facts differ: local-only=%v provider-only=%v", difference(localIdentity, providerIdentity), difference(providerIdentity, localIdentity))
	}
}

func seamHitIdentity(hits []SeamHit) []string {
	identity := make([]string, 0, len(hits))
	for _, hit := range hits {
		identity = append(identity, hit.Path+":"+hit.Symbol+":"+strconv.Itoa(hit.Line))
	}
	sort.Strings(identity)
	return identity
}

func difference(left, right []string) []string {
	counts := make(map[string]int, len(right))
	for _, value := range right {
		counts[value]++
	}
	var missing []string
	for _, value := range left {
		if counts[value] == 0 {
			missing = append(missing, value)
			continue
		}
		counts[value]--
	}
	return missing
}
