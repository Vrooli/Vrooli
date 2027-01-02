package main

import "testing"

func TestSessionDelegationForAttachedRun(t *testing.T) {
	req := sessionDelegationRequest("session-a", "Bearer example")
	if req.Resource != "agent-manager" || req.WcSessionId != "session-a" || req.AccessToken != "example" {
		t.Fatal("session delegation must bind the operator credential and session to Agent Manager")
	}
}
