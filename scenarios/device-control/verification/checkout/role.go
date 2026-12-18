// Package checkout declares the service identity shared by the worker and
// LPBS. The public client contract does not import server-side verifiers.
package checkout

import "github.com/vrooli/api-core/principalrole"

var Role = principalrole.NewRole("scenario-authenticator:device-control", "device-control:verifications.run",
	"device-control", "-verifications", "website verification")
