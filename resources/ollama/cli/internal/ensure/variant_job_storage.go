package ensure

import "path/filepath"

// VariantJobRoot resolves the resource-owned durable record directory beside
// the managed model store. The shared resource storage declaration owns this
// path; callers must not use a scenario's RESOURCE_DATA_DIR as a substitute.
func VariantJobRoot() (string, error) {
	models, err := effectiveModelRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(models), "variant-jobs"), nil
}
