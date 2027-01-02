package enroll

import onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"

// Computer is a server to join, as far as the one asking knows it.
type Computer struct {
	Host string
	// Port is where its SSH service answers from outside. 0 is the usual one.
	Port            int
	User, MachineID string
	// Rented says it is at a provider, from where nothing at home has an
	// address: Bridge's own SSH connection to it carries the way back.
	Rented bool
	// AppsOnly says it has joined already and only the apps it is rented for
	// are missing there.
	AppsOnly bool
}

// JoinRequest asks Bridge to join a server over SSH with the key it holds,
// rented here or found there. It installs Vrooli from this computer's own
// files, as Bridge's form does, so nothing has to be published first, and it
// starts no app.
func JoinRequest(c Computer) *onboardv1.StartOnboardingRequest {
	request := &onboardv1.StartOnboardingRequest{
		Host: c.Host, Port: int32(c.Port), User: c.User, MachineId: c.MachineID,
		TargetRevision: "@cp", SetupPreset: "presence", SourceMode: onboardv1.SourceMode_SOURCE_MODE_WORKING_TREE,
	}
	// A rented computer has nothing to build with and is small: Bridge sends it
	// the apps it is rented for, finished.
	if c.Rented {
		request.ReachabilityMode, request.SetupPreset = "ssh", "rental"
		if c.AppsOnly {
			request.SetupPreset = "rental-apps"
		}
	}
	return request
}
