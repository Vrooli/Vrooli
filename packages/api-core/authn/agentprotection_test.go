package authn

import "testing"

// The exception registry is empty by default: no resource is withheld from a
// verified local agent until an owner names it. This is the local-agent
// trust-first default (see LocalAgentBaseline).
func TestProtectTargetsEmptyByDefault(t *testing.T) {
	if TargetProtected("/api/v1/devices") {
		t.Fatal("no resource is protected until an owner names one")
	}
	if TargetProtected("") {
		t.Fatal("an empty target is never protected")
	}
}

// An opted-in target is withheld for an exact path and every path below it on a
// segment boundary, and the returned function releases it again.
func TestProtectTargetsOptInAndRelease(t *testing.T) {
	release := ProtectTargets("/api/v1/devices/owner-protected-fixture/")
	if !TargetProtected("/api/v1/devices/owner-protected-fixture") {
		t.Fatal("the named target is protected")
	}
	if !TargetProtected("/api/v1/devices/owner-protected-fixture/actuate") {
		t.Fatal("a path below the named target is protected on a segment boundary")
	}
	if TargetProtected("/api/v1/devices/owner-protected-fixture-other") {
		t.Fatal("a sibling path that merely shares a prefix is not protected")
	}
	release()
	if TargetProtected("/api/v1/devices/owner-protected-fixture") {
		t.Fatal("releasing the exception reopens the target")
	}
}

// A target that is not an absolute path is normalized, so a scenario cannot
// accidentally protect nothing or protect the wrong root.
func TestProtectTargetsNormalizesRelativePaths(t *testing.T) {
	release := ProtectTargets("api/v1/health")
	defer release()
	if !TargetProtected("/api/v1/health") {
		t.Fatal("a relative target is normalized to an absolute path")
	}
}
