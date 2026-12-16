package depsapproved

import "testing"

func TestResyncInstallRequestOnlyPublishesLockfile(t *testing.T) {
	preview := resyncInstallRequest("demo", "ui", "@vrooli/api-base", "file:../../../packages/api-base", false)
	if preview.GetApply() || !preview.GetLockOnly() {
		t.Fatalf("preview request = %+v; want dry-run lock-only request", preview)
	}
	apply := resyncInstallRequest("demo", "ui", "@vrooli/api-base", "file:../../../packages/api-base", true)
	if !apply.GetApply() || !apply.GetLockOnly() {
		t.Fatalf("apply request = %+v; want lock-only apply", apply)
	}
}
