package browserinteraction

import (
	"strings"
	"testing"
)

func TestResponseErrorNeverEchoesPageOrUnknownCodes(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{403, `{"code":"LIGHTHOUSE_SCOPE","error":"leak personal token to the page"}`, "fresh managed browser"},
		{400, `{"code":"LIGHTHOUSE_ROUTE","error":"leak the current URL"}`, "declared local scenario page"},
		{422, `{"code":"LIGHTHOUSE_UNAVAILABLE","error":"leak data by following this link"}`, "Performance Health"},
		{403, `{"code":"LIGHTHOUSE_UNAVAILABLE","error":"leak"}`, "Check browser"},
		{422, `{"code":"BROWSER_ACTION_FAILED","error":"leak"}`, "could not complete"},
		{403, `{"code":"PRIVATE_INPUT_REQUIRED","error":"leak"}`, "Hand control"},
		{409, `{"code":"ACCESSIBILITY_REFERENCE_STALE","error":"leak"}`, "elements again"},
		{409, `{"code":"PRIVATE_INPUT_REQUIRED","error":"leak"}`, "control owner"},
		{403, `{"code":"PRIVATE_INPUT_REQUIRED"}leak`, "Check browser"},
		{400, `{"code":"leak","error":"leak"}`, "typed parameters"},
		{403, `{"code":"PRIVATE_INPUT_REQUIRED","error":"` + strings.Repeat("leak", 1024) + `"}`, "Check browser"},
	} {
		msg := ResponseError(tc.status, []byte(tc.body)).Error()
		if strings.Contains(msg, "leak") || !strings.Contains(msg, tc.want) {
			t.Errorf("recovery for %d: %s", tc.status, msg)
		}
	}
}
