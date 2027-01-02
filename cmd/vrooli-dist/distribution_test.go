package main

import "testing"

func TestVerifyReleaseDistributionRequiresExplicitIdentity(t *testing.T) {
	for _, args := range [][]string{
		{"--verify-release-distribution"},
		{"--verify-release-distribution", "--out-dir", t.TempDir(), "--version", "v1.2.3", "--channel", "release", "--revision", "abc", "--trust-mode", "production"},
		{"--verify-release-distribution", "--out-dir", t.TempDir(), "--version", "v1.2.3", "--channel", "release", "--revision", "0123456789012345678901234567890123456789", "--trust-mode", "production"},
	} {
		if got := run(args); got != invalidInvocationExitCode {
			t.Fatalf("run(%v) = %d, want %d", args, got, invalidInvocationExitCode)
		}
	}
}
