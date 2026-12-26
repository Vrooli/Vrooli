package harness

import (
	"errors"
	"strings"
	"testing"
)

func descriptor(id string) Descriptor {
	return Descriptor{ID: id, Version: "1", ReplayFidelity: "semantic", Transport: TransportStdio, ObservationModes: []string{"accessibility-tree"}, ActionVocabulary: []string{"click"}, EffectClasses: []string{"read"}, InferenceRoles: []string{"browser-observe"}}
}

func TestRegistryQualifiesOnlyAValidReadAndSortsTheCatalog(t *testing.T) {
	r, err := NewRegistry(descriptor("z-adapter"), descriptor("a-adapter"))
	if err != nil {
		t.Fatal(err)
	}
	got := r.List()
	if len(got) != 2 || got[0].ID != "a-adapter" || got[1].ID != "z-adapter" {
		t.Fatalf("registry list = %#v", got)
	}
	noSession := r.Qualify("a-adapter", nil)
	if noSession.Outcome != OutcomeUnsupported {
		t.Fatalf("nil session qualification = %#v", noSession)
	}
	denied := r.Qualify("a-adapter", func() error { return errors.New("private diagnostics") })
	if denied.Outcome != OutcomeFailed || denied.Error == "" || strings.Contains(denied.Error, "private diagnostics") || len(denied.Evidence) != 0 {
		t.Fatalf("rejected qualification = %#v", denied)
	}
}

func TestRegistryRejectsDuplicateAndUnpinnedUpstream(t *testing.T) {
	if _, err := NewRegistry(descriptor("one"), descriptor("one")); err == nil {
		t.Fatal("expected duplicate id rejection")
	}
	d := descriptor("external")
	d.Upstream = "browser-use"
	if _, err := NewRegistry(d); err == nil {
		t.Fatal("expected unpinned upstream rejection")
	}
	d.PinnedVersion = "1.0.0"
	if _, err := NewRegistry(d); err != nil {
		t.Fatalf("pinned adapter registration: %v", err)
	}
	d.Transport = "unknown"
	if _, err := NewRegistry(d); err == nil {
		t.Fatal("expected unknown transport rejection")
	}
}

func TestRegistryReturnsDefensiveDescriptorCopies(t *testing.T) {
	r, err := NewRegistry(descriptor("one"))
	if err != nil {
		t.Fatal(err)
	}
	listed := r.List()
	listed[0].ObservationModes[0] = "mutated"
	if got := r.List()[0].ObservationModes[0]; got != "accessibility-tree" {
		t.Fatalf("registry descriptor mutated through List: %q", got)
	}
}

func TestDefaultRegistrySeparatesInstalledExternalAndUnavailableAdapters(t *testing.T) {
	r, err := NewDefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for id, pin := range map[string]string{"typed-flow": "", "accessibility-first": "", "playwright-mcp": "1.65.0", "browser-use": "1.0.3"} {
		d, ok := r.Lookup(id)
		transport := TransportStdio
		if id == "browser-use" {
			transport = TransportExternal
		}
		if !ok || d.PinnedVersion != pin || d.Transport != transport || d.Cost == "" || d.Runtime == "" {
			t.Errorf("invalid adapter %s: %+v", id, d)
		}
		reads := 0
		result := r.Qualify(id, func() error { reads++; return nil })
		if result.Outcome != OutcomeQualified || len(result.Limits) == 0 || len(result.Evidence) == 0 || reads != 1 || result.CheckedAt == "" {
			t.Errorf("%s probe: %+v, reads %+v", id, result, reads)
		}
	}
	for _, id := range []string{"vision-loop", "raw-cdp", "playwright-cli", "stagehand", "unknown"} {
		result := r.Qualify(id, func() error { t.Fatal("disabled adapter read the session"); return nil })
		if result.Outcome != OutcomeUnsupported || len(result.Limits) == 0 {
			t.Errorf("%s must be unavailable: %+v", id, result)
		}
		if d, ok := r.Lookup(id); ok && (d.Transport != TransportDisabled || len(d.ActionVocabulary) != 0) {
			t.Errorf("unimplemented harness advertised actions: %+v", d)
		}
	}
}

func TestAccessibilityFirstAdapterUsesOnlyBrokerBorrowedTreeRead(t *testing.T) {
	r, err := NewDefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	result := r.Qualify("accessibility-first", func() error { reads++; return nil })
	if result.Outcome != OutcomeQualified {
		t.Fatalf("accessibility qualification = %#v", result)
	}
	if reads != 1 || result.CheckedAt == "" {
		t.Fatalf("adapter read count = %#v", reads)
	}
	if len(result.Limits) == 0 || !strings.Contains(result.Limits[0], "read-only") {
		t.Fatalf("read-only limits missing: %#v", result)
	}
	var descriptor Descriptor
	for _, item := range r.List() {
		if item.ID == "accessibility-first" {
			descriptor = item
		}
	}
	if len(descriptor.ActionVocabulary) != 0 || descriptor.ReplayFidelity != "observation-only" {
		t.Fatalf("descriptor overstates adapter support: %#v", descriptor)
	}
}
