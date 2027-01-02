package executionwriter

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

type staticRoot struct{ root string }

// NewStaticRoot is appropriate for explicitly local tools and unit tests. Server
// wiring uses the scenario-owned routed provider instead.
func NewStaticRoot(root string) storage.RootProvider { return staticRoot{root: root} }

func (r staticRoot) Root(context.Context) (string, error) {
	if r.root == "" {
		return "", fmt.Errorf("execution artifact root is empty")
	}
	return filepath.Clean(r.root), nil
}

func (staticRoot) RecordWrite(context.Context) {}
