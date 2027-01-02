package controlplane

import "testing"

func TestTheReasonOfAFailureIsOneSentenceAndNotTheWholeLog(t *testing.T) {
	for said, want := range map[string]string{
		"starting notes...\n{\"level\":\"ERROR\",\"error\":{\"message\":\"x\"}}\n{\"success\":false,\"error\":\"the port is taken\"}\n": "the port is taken",
		"panic: something\n": "",
		"":                   "",
	} {
		if got := failureReason([]byte(said)); got != want {
			t.Errorf("failureReason(%q) = %q, want %q", said, got, want)
		}
	}
}
