package resources

import (
	"fmt"

	"github.com/vrooli/vrooli/internal/sourcecontract"
	"github.com/vrooli/vrooli/internal/stateformat"
)

// ResourceStorageStateFormat describes the resource storage layout as a store
// that declares a format and owns no bytes: the bytes it selects belong to
// resources in project trees, which no transition can snapshot.
//
// The contract is the layout rule itself, frozen in sourcecontract. A type
// digest would be empty here, and an opaque identity would force a transition
// for every unrelated edit to the package. A changed layout sends a restored
// prior image to different paths with the same names, which is why it
// participates at all rather than being treated as ordinary behaviour.
func ResourceStorageStateFormat() (stateformat.Store, error) {
	contract, ok := sourcecontract.Frozen("resource-storage")
	if !ok {
		return stateformat.Store{}, fmt.Errorf("resource-storage has no frozen source contract")
	}
	if !contract.Valid() {
		return stateformat.Store{}, sourcecontract.Incomplete(contract)
	}
	return stateformat.Store{
		Name:         "resource-storage",
		Write:        1,
		Reads:        []stateformat.Version{1},
		Schemas:      map[stateformat.Version]string{1: contract.Digest},
		ContractOnly: true,
	}, nil
}
