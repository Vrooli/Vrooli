package desktopowner

// A managed companion can exit before the private listener is available.
// Its parent can report the failed step without forwarding log output,
// account details or any screen content. No exit code grants access.
const (
	ExitDesktopLogin       = 41
	ExitDesktopNotApproved = 42
	ExitDesktopListener    = 43
)
