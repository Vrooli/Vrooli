//go:build !linux

package buildinfo

import "time"

// Ownership checks and ELF detection are Linux-specific.
func SweepLocalCLIPublicationCopies(string, time.Time, func(string)) error { return nil }
