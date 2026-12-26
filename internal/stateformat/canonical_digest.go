package stateformat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

func canonicalDigest(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func storeIndex(stores []Store) map[string]Store {
	index := make(map[string]Store, len(stores))
	for _, store := range stores {
		index[store.Name] = store
	}
	return index
}

func sortedStoreNames(index map[string]Store) []string {
	names := make([]string, 0, len(index))
	for name := range index {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sharedVersions(a, b map[Version]string) []Version {
	versions := make([]Version, 0)
	for v := range a {
		if _, ok := b[v]; ok {
			versions = append(versions, v)
		}
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i] < versions[j] })
	return versions
}

func containsVersion(versions []Version, want Version) bool {
	for _, v := range versions {
		if v == want {
			return true
		}
	}
	return false
}

func isDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// Coverage classifies a manifest by what a forced transition can restore. It is
// the one place that decides what "declared state" means, so the receipt, the
// console warning and `vrooli doctor` cannot drift apart.
type Coverage struct {
	// Declared stores name at least one state path that a transition snapshots.
	Declared int
	// ContractOnly stores declare a format but own no bytes.
	ContractOnly int
	// Discardable stores own derived bytes that a transition never restores.
	Discardable int
	// External stores own authoritative bytes outside the transition's scope.
	External int
	// Unmigrated stores declare neither a format kind nor any path: a store
	// that arrived without a classification. Every registered owner is
	// classified today, so a non-zero count is a defect worth reporting.
	Unmigrated int
	// Total is every store in the manifest.
	Total int
}

// Coverage returns the restore coverage of the manifest.
func (m Manifest) Coverage() Coverage {
	var coverage Coverage
	for _, store := range m.Stores {
		switch {
		case store.ContractOnly:
			coverage.ContractOnly++
		case store.Discardable:
			coverage.Discardable++
		case store.External:
			coverage.External++
		case len(store.StatePaths) > 0:
			coverage.Declared++
		default:
			coverage.Unmigrated++
		}
	}
	coverage.Total = len(m.Stores)
	return coverage
}

// DiscardableStore describes an owner whose persisted bytes are derived: a
// cache, a stamp or a generated report. It makes no compatibility claim, and a
// forced transition does not snapshot it.
//
// The classification is only valid when every reader treats a missing, corrupt
// or unknown-version file as a miss and regenerates. Declaring one that does
// not would let a rollback run on bytes it misinterprets, so the claim is
// reviewed exactly like ContractOnly. The digest is per-name so two
// discardable stores never share an identity by accident.
func DiscardableStore(name string) (Store, error) {
	digest, err := DigestSchema("discardable:" + name)
	if err != nil {
		return Store{}, err
	}
	return Store{Name: name, Write: 1, Reads: []Version{1}, Schemas: map[Version]string{1: digest}, Discardable: true}, nil
}
