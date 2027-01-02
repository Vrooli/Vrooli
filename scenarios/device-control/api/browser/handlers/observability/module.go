// Package observability exposes private diagnostics over the installed
// browser driver’s authenticated command channel.
package observability

import (
	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/connectx"

	observabilityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/observability/observabilityconnect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

func Module(client *driver.Client, log *logrus.Logger) connectx.ServiceMount {
	path, handler := observabilityconnect.NewObservabilityServiceHandler(&service{client: client, log: log})
	return connectx.ServiceMount{Path: path, Handler: handler}
}
