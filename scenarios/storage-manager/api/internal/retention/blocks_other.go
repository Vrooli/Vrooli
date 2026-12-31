//go:build !linux

package retention

import "io/fs"

func newAllocation() *int64             { return nil }
func addAllocation(*int64, fs.FileInfo) {}
