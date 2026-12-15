//go:build darwin || windows

package collectors

func emptyNetworkStats() map[string]interface{} {
	return map[string]interface{}{
		"bytes_sent": int64(0), "bytes_recv": int64(0),
		"packets_sent": int64(0), "packets_recv": int64(0),
		"errors_in": int64(0), "errors_out": int64(0),
		"dropped_in": int64(0), "dropped_out": int64(0),
	}
}
