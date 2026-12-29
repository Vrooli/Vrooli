//go:build !windows

package main

import "testing"

func TestTmuxControlSafe(t *testing.T) {
	for version, want := range map[string]bool{
		"": false, "next-3.7": false, "3.4": false, "3.6b": false,
		"3.7": true, "3.7a": true, "3.10": true, "4.0": true,
	} {
		if got := tmuxControlSafe(version); got != want {
			t.Errorf("tmuxControlSafe(%q) = %v, want %v", version, got, want)
		}
	}
}
