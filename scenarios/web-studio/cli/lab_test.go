package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLabRequests(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(file, []byte(`{"agent":"critic"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		args         []string
		method, path string
	}{
		{[]string{"list"}, "GET", ""}, {[]string{"claim", "critic"}, "POST", "/claim"}, {[]string{"schedule", file}, "PUT", "/schedule"}, {[]string{"complete", "job-1", file}, "POST", "/jobs/job-1/complete"}, {[]string{"batch", file}, "POST", "/jobs"}, {[]string{"review", file}, "POST", "/reviews"},
	} {
		m, p, _, err := labRequest(tt.args)
		if err != nil || m != tt.method || p != tt.path {
			t.Errorf("%v got %s %s %v", tt.args, m, p, err)
		}
	}
	for _, args := range [][]string{nil, {"unknown", file}, {"complete", "..", file}, {"claim", ""}, {"batch"}} {
		if _, _, _, err := labRequest(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
