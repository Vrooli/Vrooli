//go:build !darwin

package readings

import "github.com/shirou/gopsutil/v4/mem"

// Memory counts what cannot be dropped: everything except what the system says
// is available, so file cache does not count as use.
func (hostSource) Memory() (Usage, bool) {
	stat, err := mem.VirtualMemory()
	if err != nil || stat.Total == 0 || stat.Available > stat.Total {
		return Usage{}, false
	}
	used := int64(stat.Total - stat.Available)                // #nosec G115 -- installed memory is far below 8 EiB.
	return Usage{Used: &used, Total: int64(stat.Total)}, true // #nosec G115
}
