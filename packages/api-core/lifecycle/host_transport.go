package lifecycle

import "errors"

// ErrHostLifecycleUnsupported indicates that native Unix peer identity is
// unavailable on this platform.
var ErrHostLifecycleUnsupported = errors.New("host lifecycle transport is unsupported")
