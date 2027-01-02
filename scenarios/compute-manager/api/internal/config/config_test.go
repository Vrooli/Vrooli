package config

import (
	"testing"
	"time"
)

func TestLoadUsesDeclaredDefaults(t *testing.T) {
	t.Setenv("COMPUTE_MANAGER_RECONCILE_INTERVAL", "")
	t.Setenv("COMPUTE_MANAGER_EXPIRY_INTERVAL", "")
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.ReconcileInterval != 15*time.Minute || got.ExpiryInterval != time.Minute {
		t.Fatalf("defaults = %+v", got)
	}
}

func TestLoadRejectsInvalidDuration(t *testing.T) {
	t.Setenv("COMPUTE_MANAGER_EXPIRY_INTERVAL", "later")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid duration error")
	}
}

func TestLoadTakesPretendProviders(t *testing.T) {
	t.Setenv("COMPUTE_MANAGER_PRETEND_PROVIDERS", `{"a":"http://127.0.0.1:9/a"}`)
	if got, err := Load(); err != nil || got.PretendProviders["a"] != "http://127.0.0.1:9/a" {
		t.Fatalf("%v %v", got.PretendProviders, err)
	}
	t.Setenv("COMPUTE_MANAGER_PRETEND_PROVIDERS", "a=b")
	if _, err := Load(); err == nil {
		t.Fatal("took an unreadable list, which would leave the real providers in place")
	}
}
