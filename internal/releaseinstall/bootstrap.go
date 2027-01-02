package releaseinstall

import (
	"errors"
	"fmt"

	"github.com/vrooli/vrooli/internal/buildinfo"
)

// BootstrapRuntimeHome pins the immutable runtime-home authority embedded by a
// governed native build before a consumer resolves any runtime-home path.
//
// Source and developer builds carry no embedded authority and keep resolving
// from their source contract. A malformed embedded authority always fails
// closed. When requireCompiled is true (a source-free packaged process), a
// missing embedded authority also fails closed so the process can never fall
// back to an operator-supplied source tree.
func BootstrapRuntimeHome(requireCompiled bool) error {
	if buildinfo.RuntimeHomeSnapshotBase64 == "" {
		if requireCompiled {
			return errors.New("compiled runtime-home authority is required for a source-free installation")
		}
		return nil
	}
	if err := buildinfo.PinCompiledRuntimeHome(); err != nil {
		return fmt.Errorf("pin compiled runtime home: %w", err)
	}
	return nil
}
