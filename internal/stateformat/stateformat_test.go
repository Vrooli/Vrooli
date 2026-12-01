package stateformat

import (
	"strings"
	"testing"
)

func digestOf(t *testing.T, label string) string {
	t.Helper()
	digest, err := DigestSchema(label)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func manifestOf(t *testing.T, stores ...Store) Manifest {
	t.Helper()
	if err := SortStores(stores); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Format: ManifestFormat, Stores: stores}
	if err := manifest.Seal(); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func storeOf(t *testing.T, name string, write Version, reads []Version, additive Version, versions ...Version) Store {
	t.Helper()
	schemas := make(map[Version]string, len(versions))
	for _, v := range versions {
		schemas[v] = digestOf(t, name+"-"+strings.Repeat("v", int(v)))
	}
	return Store{Name: name, Write: write, Reads: reads, AdditiveFrom: additive, Schemas: schemas}
}

func TestCheckIdenticalIsCompatible(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 17, []Version{16, 17}, 0, 16, 17))
	candidate := manifestOf(t, storeOf(t, "registry", 17, []Version{16, 17}, 0, 16, 17))
	got := Check(prior, candidate)
	if !got.AllowsAutomaticRollback() {
		t.Fatalf("identical manifests must be compatible: %+v", got)
	}
}

func TestCheckAdditiveBumpIsCompatible(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{15, 16}, 0, 15, 16))
	candidate := manifestOf(t, storeOf(t, "registry", 17, []Version{15, 16, 17}, 16, 15, 16, 17))
	got := Check(prior, candidate)
	if !got.AllowsAutomaticRollback() {
		t.Fatalf("an additive bump must be compatible: %+v", got)
	}
}

func TestCheckAdditiveChainIsCompatible(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{14, 15, 16}, 0, 14, 15, 16))
	candidate := manifestOf(t, storeOf(t, "registry", 18, []Version{14, 15, 16, 17, 18}, 16, 14, 15, 16, 17, 18))
	got := Check(prior, candidate)
	if !got.AllowsAutomaticRollback() {
		t.Fatalf("an additive chain from the serving version must be compatible: %+v", got)
	}
}

func TestCheckBreakingBumpIsBreaking(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{15, 16}, 0, 15, 16))
	candidate := manifestOf(t, storeOf(t, "registry", 17, []Version{15, 16, 17}, 0, 15, 16, 17))
	got := Check(prior, candidate)
	if got.AllowsAutomaticRollback() || got.Verdict != Breaking {
		t.Fatalf("a bump without an additive claim must break: %+v", got)
	}
	if !hasKind(got, ChangePriorUnreadable) {
		t.Fatalf("expected prior-cannot-read change: %+v", got)
	}
}

func TestCheckCandidateMustReadServing(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{15, 16}, 0, 15, 16))
	candidate := manifestOf(t, storeOf(t, "registry", 17, []Version{17}, 16, 17))
	got := Check(prior, candidate)
	if got.Verdict != Breaking || !hasKind(got, ChangeCandidateUnreadable) {
		t.Fatalf("a candidate that cannot read the serving data must break: %+v", got)
	}
}

func TestCheckMigrationReachIsEnough(t *testing.T) {
	// A candidate that upgrades v16 in place does not need to decode v16.
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{15, 16}, 0, 15, 16))
	candidate := storeOf(t, "registry", 17, []Version{17}, 16, 17)
	candidate.MigratesFrom = 16
	got := Check(prior, manifestOf(t, candidate))
	if !got.AllowsAutomaticRollback() {
		t.Fatalf("a candidate that migrates the serving version must be compatible: %+v", got)
	}
}

func TestCheckSharedVersionMustKeepItsSchema(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16))
	candidate := storeOf(t, "registry", 16, []Version{16}, 0, 16)
	candidate.Schemas[16] = digestOf(t, "rewritten-v16")
	got := Check(prior, manifestOf(t, candidate))
	if got.Verdict != Breaking || !hasKind(got, ChangeSchema) {
		t.Fatalf("a rewritten version must break: %+v", got)
	}
}

func TestCheckNewStoreIsCompatible(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16))
	candidate := manifestOf(t,
		storeOf(t, "registry", 16, []Version{16}, 0, 16),
		storeOf(t, "cache", 1, []Version{1}, 0, 1),
	)
	got := Check(prior, candidate)
	if !got.AllowsAutomaticRollback() {
		t.Fatalf("a store the serving image never reads is inert: %+v", got)
	}
	if !hasKind(got, ChangeAdded) {
		t.Fatalf("expected an informational added-store change: %+v", got)
	}
}

func TestCheckRemovedStoreIsBreaking(t *testing.T) {
	prior := manifestOf(t,
		storeOf(t, "registry", 16, []Version{16}, 0, 16),
		storeOf(t, "cache", 1, []Version{1}, 0, 1),
	)
	candidate := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16))
	got := Check(prior, candidate)
	if got.Verdict != Breaking || !hasKind(got, ChangeRemoved) {
		t.Fatalf("removing a store a rollback may read must break: %+v", got)
	}
}

func TestCheckUnknownManifestIsUnknown(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16))
	candidate := prior
	candidate.Format = 99
	got := Check(prior, candidate)
	if got.Verdict != Unknown || got.AllowsAutomaticRollback() {
		t.Fatalf("an unknown manifest format must be unknown, never compatible: %+v", got)
	}
	if !hasKind(got, ChangeUnqualified) {
		t.Fatalf("expected an unqualified change: %+v", got)
	}
}

func TestCheckTamperedDigestIsUnknown(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16))
	candidate := prior
	candidate.Digest = digestOf(t, "not-the-manifest")
	got := Check(prior, candidate)
	if got.Verdict != Unknown {
		t.Fatalf("a manifest that does not match its digest must be unknown: %+v", got)
	}
}

func TestDigestSchemaIsStableAcrossMapOrder(t *testing.T) {
	first, err := DigestSchema(map[string]any{"a": 1, "b": []int{2, 3}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := DigestSchema(map[string]any{"b": []int{2, 3}, "a": 1})
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("canonical digest depends on map order: %s != %s", first, second)
	}
}

func TestSortStoresRejectsDuplicatesAndMisorderedReads(t *testing.T) {
	if err := SortStores([]Store{
		{Name: "a", Write: 1, Reads: []Version{1}, Schemas: map[Version]string{1: digestOf(t, "a")}},
		{Name: "a", Write: 1, Reads: []Version{1}, Schemas: map[Version]string{1: digestOf(t, "a")}},
	}); err == nil {
		t.Fatal("duplicate store names must be rejected")
	}
	if err := SortStores([]Store{
		{Name: "a", Write: 2, Reads: []Version{2, 1}, Schemas: map[Version]string{1: digestOf(t, "1"), 2: digestOf(t, "2")}},
	}); err == nil {
		t.Fatal("unsorted reads must be rejected")
	}
}

func hasKind(assessment Assessment, kind string) bool {
	for _, change := range assessment.Changes {
		if change.Kind == kind {
			return true
		}
	}
	return false
}

func TestVocabularyAdditionIsBreaking(t *testing.T) {
	priorStore := storeOf(t, "ledger", 4, []Version{4}, 0, 4)
	priorStore.Vocabulary = CanonicalVocabulary("reserved", "granted")
	candidateStore := storeOf(t, "ledger", 4, []Version{4}, 0, 4)
	candidateStore.Vocabulary = CanonicalVocabulary("reserved", "granted", "draining")
	got := Check(manifestOf(t, priorStore), manifestOf(t, candidateStore))
	if got.AllowsAutomaticRollback() {
		t.Fatalf("a value the serving image cannot read must block automatic rollback: %+v", got)
	}
	found := false
	for _, change := range got.Changes {
		if change.Kind == ChangeVocabulary {
			found = true
			if !strings.Contains(change.Detail, "draining") {
				t.Fatalf("vocabulary change must name the added value: %+v", change)
			}
		}
	}
	if !found {
		t.Fatalf("vocabulary addition was not reported: %+v", got)
	}
}

func TestVocabularyRemovalIsCompatible(t *testing.T) {
	priorStore := storeOf(t, "ledger", 4, []Version{4}, 0, 4)
	priorStore.Vocabulary = CanonicalVocabulary("reserved", "granted", "draining")
	candidateStore := storeOf(t, "ledger", 4, []Version{4}, 0, 4)
	candidateStore.Vocabulary = CanonicalVocabulary("reserved", "granted")
	got := Check(manifestOf(t, priorStore), manifestOf(t, candidateStore))
	if !got.AllowsAutomaticRollback() {
		t.Fatalf("dropping a value the candidate never writes is safe: %+v", got)
	}
}

func TestCanonicalVocabularyDeduplicatesAndSorts(t *testing.T) {
	got := CanonicalVocabulary("granted", "reserved", "granted", "")
	want := []string{"granted", "reserved"}
	if len(got) != len(want) {
		t.Fatalf("vocabulary = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("vocabulary = %v, want %v", got, want)
		}
	}
}

func TestStoreRejectsUncanonicalVocabulary(t *testing.T) {
	store := storeOf(t, "ledger", 4, []Version{4}, 0, 4)
	store.Vocabulary = []string{"granted", "granted"}
	if err := store.validate(); err == nil {
		t.Fatal("a duplicated vocabulary entry must be rejected")
	}
	store.Vocabulary = []string{"reserved", "granted"}
	if err := store.validate(); err == nil {
		t.Fatal("an unsorted vocabulary must be rejected")
	}
}

func TestComposeDigestDistinguishesComponentBoundaries(t *testing.T) {
	if ComposeDigest("ab", "c") == ComposeDigest("a", "bc") {
		t.Fatal("component boundaries must participate in the digest")
	}
	first := ComposeDigest("a", "b")
	second := ComposeDigest("a", "b")
	if first != second {
		t.Fatal("compose digest is not stable")
	}
}

func TestStatePathWildcardsAreOneWholeSegment(t *testing.T) {
	valid := storeOf(t, "process-records", 1, []Version{1}, 0, 1)
	valid.StatePaths = []string{"processes/scenarios/*/*.json", "state/scenarios/*/logs/*.log", "cache/*/index-*.json"}
	if err := valid.validate(); err != nil {
		t.Fatalf("whole-segment wildcards must be accepted: %v", err)
	}
	for _, bad := range []string{
		"processes/*/../../escape.json", // traversal
		"/state/absolute.json",          // absolute
		"state//double.json",            // empty segment
	} {
		store := storeOf(t, "process-records", 1, []Version{1}, 0, 1)
		store.StatePaths = []string{bad}
		if err := store.validate(); err == nil {
			t.Fatalf("state path %q must be rejected", bad)
		}
	}
}

func TestCoverageClassifiesEveryStoreExactlyOnce(t *testing.T) {
	declared := storeOf(t, "declared", 1, []Version{1}, 0, 1)
	declared.StatePaths = []string{"state/declared.json"}
	contractOnly := storeOf(t, "contract", 1, []Version{1}, 0, 1)
	contractOnly.ContractOnly = true
	unmigrated := storeOf(t, "opaque", 1, []Version{1}, 0, 1)
	coverage := manifestOf(t, declared, contractOnly, unmigrated).Coverage()
	if coverage.Declared != 1 || coverage.ContractOnly != 1 || coverage.Unmigrated != 1 || coverage.Total != 3 {
		t.Fatalf("coverage = %+v, want 1/1/1 of 3", coverage)
	}
}

func TestCheckDiscardableStoreCarriesNoCompatibilityContract(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16), discardable(t, "cache", "prior"))
	candidate := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16), discardable(t, "cache", "candidate"))
	if got := Check(prior, candidate); !got.AllowsAutomaticRollback() {
		t.Fatalf("a cache both images can rebuild must not break a rollback: %+v", got)
	}
}

func TestCheckDiscardableRemovalIsCompatible(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16), discardable(t, "cache", "prior"))
	candidate := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16))
	got := Check(prior, candidate)
	if !got.AllowsAutomaticRollback() || !hasKind(got, ChangeRemoved) {
		t.Fatalf("a discardable store may be removed: %+v", got)
	}
}

func TestCheckDiscardingAnAuthoritativeStoreNeedsATransition(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "ledger", 1, []Version{1}, 0, 1))
	candidate := manifestOf(t, discardable(t, "ledger", "candidate"))
	got := Check(prior, candidate)
	if got.Verdict != Breaking || !hasKind(got, ChangeDiscardable) {
		t.Fatalf("declaring an authoritative store discardable throws data away; it must be reviewed: %+v", got)
	}
}

func TestDiscardableStoreIsExplicitAndNeverSnapshotted(t *testing.T) {
	store, err := DiscardableStore("lifecycle-cache")
	if err != nil {
		t.Fatal(err)
	}
	if !store.Discardable || store.ContractOnly || len(store.StatePaths) != 0 {
		t.Fatalf("discardable store = %+v", store)
	}
	if err := SortStores([]Store{store}); err != nil {
		t.Fatalf("discardable store is invalid: %v", err)
	}
	candidates := []Store{
		{Name: "a", Write: 1, Reads: []Version{1}, Schemas: store.Schemas, Discardable: true, StatePaths: []string{"state/a"}},
		{Name: "b", Write: 1, Reads: []Version{1}, Schemas: store.Schemas, Discardable: true, ContractOnly: true},
	}
	for _, candidate := range candidates {
		if err := SortStores([]Store{candidate}); err == nil {
			t.Fatalf("accepted a contradictory discardable store: %+v", candidate)
		}
	}
}

func TestCoverageCountsDiscardableSeparately(t *testing.T) {
	declared := storeOf(t, "declared", 1, []Version{1}, 0, 1)
	declared.StatePaths = []string{"state/declared.json"}
	coverage := manifestOf(t, declared, discardable(t, "cache", "d"), discardable(t, "cache2", "d")).Coverage()
	if coverage.Declared != 1 || coverage.Discardable != 2 || coverage.ContractOnly != 0 || coverage.Unmigrated != 0 || coverage.Total != 3 {
		t.Fatalf("coverage = %+v, want 1 declared / 2 discardable of 3", coverage)
	}
}

func discardable(t *testing.T, name, label string) Store {
	t.Helper()
	digest, err := DigestSchema("discardable:" + label)
	if err != nil {
		t.Fatal(err)
	}
	return Store{Name: name, Write: 1, Reads: []Version{1}, Schemas: map[Version]string{1: digest}, Discardable: true}
}

func TestExternalStoreKeepsTheCompatibilityGateAndIsNeverSnapshotted(t *testing.T) {
	prior := manifestOf(t, externalStore(t, "resources", "v1"))
	candidate := manifestOf(t, externalStore(t, "resources", "v2"))
	if got := Check(prior, candidate); got.Verdict != Breaking || !hasKind(got, ChangeSchema) {
		t.Fatalf("external bytes are still format-sensitive; a shape change must break: %+v", got)
	}
	// It declares no paths because the transition cannot reach them.
	bad := externalStore(t, "resources", "v1")
	bad.StatePaths = []string{"state/resources.json"}
	if err := SortStores([]Store{bad}); err == nil {
		t.Fatal("accepted an external store with runtime-home paths")
	}
}

func TestCoverageCountsExternalSeparately(t *testing.T) {
	coverage := manifestOf(t, externalStore(t, "resources", "r"), discardable(t, "cache", "d")).Coverage()
	if coverage.External != 1 || coverage.Discardable != 1 || coverage.Unmigrated != 0 || coverage.Total != 2 {
		t.Fatalf("coverage = %+v, want 1 external / 1 discardable of 2", coverage)
	}
}

func externalStore(t *testing.T, name, label string) Store {
	t.Helper()
	return Store{Name: name, Write: 1, Reads: []Version{1}, Schemas: map[Version]string{1: digestOf(t, label)}, External: true}
}

// A contract-only store owns no bytes, so retiring one of two overlapping
// owners must not force a transition the way removing an authoritative store
// does.
func TestCheckContractOnlyRemovalIsCompatible(t *testing.T) {
	prior := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16), contractOnly(t, "legacy-contract", "c"))
	candidate := manifestOf(t, storeOf(t, "registry", 16, []Version{16}, 0, 16))
	got := Check(prior, candidate)
	if !got.AllowsAutomaticRollback() || !hasKind(got, ChangeRemoved) {
		t.Fatalf("a contract-only store may be retired: %+v", got)
	}
}

func contractOnly(t *testing.T, name, label string) Store {
	t.Helper()
	return Store{Name: name, Write: 1, Reads: []Version{1}, Schemas: map[Version]string{1: digestOf(t, label)}, ContractOnly: true}
}
