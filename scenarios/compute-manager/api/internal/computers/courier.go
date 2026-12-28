package computers

import "context"

// Sent is the Courier for a computer that Bridge sent System Monitor to,
// finished, while it joined. What is left is to start it, as on any computer.
type Sent struct {
	Installer
	// OS and Arch are this computer's, which packages are made for.
	OS, Arch string
	// Sends says that the Bridge running now would send it.
	Sends func(context.Context) bool
}

func (s Sent) Suits(ctx context.Context, os, arch string) (bool, string) {
	switch {
	case os != "linux" || s.OS != os:
		return false, "System Monitor can only be sent to a Linux computer from a Linux computer."
	case arch != s.Arch:
		return false, "System Monitor can only be sent to a computer with the same kind of processor as this one."
	case !s.Sends(ctx):
		return false, "The Bridge app on this computer cannot send System Monitor yet. Update Vrooli first."
	}
	return true, ""
}

func (s Sent) Send(ctx context.Context, nodeID, requestID string) (string, error) {
	return s.Install(ctx, nodeID, requestID)
}

func (s Sent) Sending(ctx context.Context, operationID string) (Progress, error) {
	return s.Installing(ctx, operationID)
}
