package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUsageIdentityIndexDistinguishesActiveRetiredAndUnresolved(t *testing.T) {
	config := t.TempDir()
	if err := os.MkdirAll(filepath.Join(config, "skills", "packs", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SaveJSON(filepath.Join(config, "skills", "_pack-order.json"), &PackOrder{ActivePacks: []string{"core"}}); err != nil {
		t.Fatal(err)
	}
	s := NewFileSkillStore(config)
	ctx := context.Background()
	if err := s.Create(ctx, "core", &Skill{ID: "active-demo", Name: "Active", Status: StatusActive}, "# Active"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "core", &Skill{ID: "retired-demo", Name: "Retired", Status: StatusActive}, "# Retired"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "core", &Skill{ID: "retire-requested-demo", Name: "Retirement pending", Status: StatusActive}, "# Retirement pending"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Retire(ctx, "retired-demo", "operator", "verified lifecycle fixture", []string{"audit://fixture"}); err != nil {
		t.Fatal(err)
	}
	s.moveDir = func(string, string) error { return errors.New("injected move failure") }
	if _, err := s.Retire(ctx, "retire-requested-demo", "operator", "failed move fixture", []string{"audit://failed-move"}); err == nil {
		t.Fatal("retirement unexpectedly moved the active directory")
	}
	if err := os.MkdirAll(filepath.Join(config, "skills", "retired", "core", "incomplete-demo"), 0o755); err != nil {
		t.Fatal(err)
	}

	identities, err := s.UsageIdentityIndex(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := identities["active-demo"]; got.Status != "active" || got.Pack != "core" {
		t.Fatalf("active identity = %#v", got)
	}
	if got := identities["retired-demo"]; got.Status != "retired" || got.Pack != "core" || got.LifecycleAction != "retired" || got.RetiredAt == "" {
		t.Fatalf("retired identity = %#v", got)
	}
	if got := identities["incomplete-demo"]; got.Status != "unresolved" {
		t.Fatalf("incomplete lifecycle identity = %#v", got)
	}
	if got := identities["retire-requested-demo"]; got.Status != "unresolved" || got.LifecycleAction != "retire_requested" {
		t.Fatalf("failed retirement identity = %#v", got)
	}
	if _, ok := identities["missing-demo"]; ok {
		t.Fatalf("missing identity unexpectedly present: %#v", identities["missing-demo"])
	}
}
