package hostsession

import "time"

// BootedAt is when this computer came up, on the clock as it is set now. It is
// exact to a few seconds.
func BootedAt() (time.Time, error) {
	return bootedAt(time.Now())
}
