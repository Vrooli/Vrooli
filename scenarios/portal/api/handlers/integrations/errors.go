package integrations

import "errors"

var (
	errRegistryUnavailable = errors.New("integration registry is not configured")
	errUnknownOverride     = errors.New("override must be auto, force-off or force-passive")
)
