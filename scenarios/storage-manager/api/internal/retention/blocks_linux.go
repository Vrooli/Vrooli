package retention

import (
	"io/fs"
	"syscall"
)

// Single-link allocation is a review signal. It omits directory metadata
// and all hard links, and cannot establish reclaimability or extent sharing.
func newAllocation() *int64 { return new(int64) }
func addAllocation(dst *int64, info fs.FileInfo) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink == 1 {
		*dst += int64(st.Blocks) * 512
	}
}
