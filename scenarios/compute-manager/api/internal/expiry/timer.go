// Package expiry owns the rental deadline and the guest shutdown guard.
package expiry

import (
	"fmt"
	"time"
)

// RenderTimer wakes the guest at the original UTC deadline. A stopped server
// can still incur charges, so only provider readback closes a rental.
func RenderTimer(deadline time.Time) string {
	return fmt.Sprintf(`[Unit]
Description=Vrooli compute instance expiry

[Timer]
Unit=vrooli-expiry.service
OnCalendar=%s
AccuracySec=1s
Persistent=true

[Install]
WantedBy=timers.target
`, deadline.UTC().Format("2006-01-02 15:04:05 UTC"))
}
