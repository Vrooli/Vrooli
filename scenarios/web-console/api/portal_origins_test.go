package main

import (
	"slices"
	"testing"
)

func TestPortalOrigins(t *testing.T) {
	got := portalOrigins(3456, " https://portal.example/,http://remote,https://*.example,https://example/path,https://user@host,null")
	if !slices.Equal(got, []string{"http://127.0.0.1:3456", "http://localhost:3456", "http://[::1]:3456", "https://portal.example"}) || len(portalOrigins(0, "")) != 0 {
		t.Fatal(got)
	}
}
