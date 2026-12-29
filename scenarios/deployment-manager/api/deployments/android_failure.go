package deployments

import (
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/vrooli/api-core/servicetoken"
)

type androidResponseError struct {
	method, path string
	status       int
}

func (e *androidResponseError) Error() string {
	return fmt.Sprintf("scenario-to-android %s %s returned %d", e.method, e.path, e.status)
}

var errAndroidDiscovery = errors.New("resolve scenario-to-android")
var errAndroidReceipt = errors.New("unverified Android package")

// AndroidBuildMessage returns text safe for durable build history. Credential
// failures and producer bodies can contain information about the host.
func AndroidBuildMessage(err error) string {
	var response *androidResponseError
	var network net.Error
	switch {
	case errors.Is(err, errAndroidDiscovery):
		return "Couldn’t locate Scenario to Android. Start the Android builder and try again."
	case errors.Is(err, servicetoken.ErrNotIssued), errors.Is(err, servicetoken.ErrNotConfigured):
		return "Android access is unavailable. Ask an operator to review deployment-manager-scenario-to-android in Scenario Authenticator."
	case errors.Is(err, servicetoken.ErrRateLimited):
		return "Scenario Authenticator is limiting Android requests. Wait a minute before retrying."
	case tokenRejected(err):
		return "Scenario Authenticator could not verify Android access. Check the service grant for deployment-manager-scenario-to-android."
	case errors.Is(err, errAndroidReceipt):
		return "The Android package did not match this preview. Check the app, version and debug signing before rebuilding."
	case errors.As(err, &response):
		return response.buildMessage()
	case errors.As(err, &network):
		return "Lost contact with Scenario to Android. Check its build history before retrying."
	default:
		return "No verified Android package. Check Scenario to Android and its build log."
	}
}

func (e *androidResponseError) buildMessage() string {
	switch e.status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "Scenario to Android denied the build. Review deployment-manager-scenario-to-android write access in Scenario Authenticator."
	case http.StatusUnprocessableEntity:
		return "Scenario to Android couldn’t build this web bundle. Check the Android build log for bundle or SDK errors."
	default:
		return fmt.Sprintf("Scenario to Android returned HTTP %d. Check the Android builder before retrying.", e.status)
	}
}

func tokenRejected(err error) bool {
	return errors.Is(err, servicetoken.ErrExchangeFailed) || errors.Is(err, servicetoken.ErrIdentityMismatch) || errors.Is(err, servicetoken.ErrNoUsableToken)
}
