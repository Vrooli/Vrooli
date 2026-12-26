package scenariocli

import (
	"strings"
	"testing"
)

func TestScenarioWaitCommandRoundTrip(t *testing.T) {
	for _, id := range []string{"", "startop-example"} {
		cmd := ScenarioWaitCommand("example@shadow", id)
		req, err := ParseWaitRequest(false, strings.Fields(cmd)[3:])
		if err != nil || req.OperationID != id || req.Name != "example@shadow" || !req.JSON {
			t.Fatalf("%q = %+v, %v", cmd, req, err)
		}
	}
	if _, err := ParseWaitRequest(false, []string{"example", "--operation-id", " "}); err == nil {
		t.Fatal("empty selector must not silently attach to latest")
	}
}
