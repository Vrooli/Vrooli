//go:build !linux

package setupprivilege

import (
	"context"
	"fmt"
	"runtime"
)

func RunSystemA2AssetCommit(context.Context, string, A2AssetReceipt) error {
	return fmt.Errorf("A2 asset commit through the setup privilege session is unsupported on %s", runtime.GOOS)
}
