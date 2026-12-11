package models

import (
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/variantjobs"
)

// OpenVariantJobStore resolves the resource-owned state directory and opens the
// durable variant job ledger. It intentionally does not create model artifacts
// or acquire capacity; those actions happen only after explicit admission.
func OpenVariantJobStore() (*variantjobs.FileStore, error) {
	root, err := ensure.VariantJobRoot()
	if err != nil {
		return nil, err
	}
	return variantjobs.NewFileStore(root)
}
