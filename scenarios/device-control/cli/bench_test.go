package main

import "testing"

func BenchmarkCommandStartup(b *testing.B) {
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("VROOLI_CLI_CONFIG_DIR", home)
	b.Setenv("DEVICE_CONTROL_API_BASE_URL", "http://127.0.0.1:1")
	b.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "local-fixture")
	b.ReportAllocs()
	for b.Loop() {
		app, err := NewApp()
		if err != nil || app == nil {
			b.Fatalf("prepare commands: %v", err)
		}
	}
}
