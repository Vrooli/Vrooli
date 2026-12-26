package backends

import (
	"context"
	"errors"
	"strings"
	"testing"

	"image-tools/internal/storage"
)

func TestBuiltinProviderKeepsOperationsAndExecutionContract(t *testing.T) {
	ops := []string{"one"}
	provider := NewBuiltinProvider("local", "analysis", ops, func(_ context.Context, req Request) error {
		if req.Operation != "one" {
			t.Fatalf("operation = %q", req.Operation)
		}
		return nil
	})
	ops[0] = "changed"
	if got := provider.Operations()[0]; got != "one" {
		t.Fatalf("constructor retained caller-owned operations: %q", got)
	}
	if got := provider.Operations(); len(got) != 1 || got[0] != "one" {
		t.Fatalf("operations = %v", got)
	}
	got, err := provider.Execute(context.Background(), Request{
		Operation: "one",
		Output:    storage.OutputTarget{LocalPath: "/tmp/result"},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got.OutputRef != "/tmp/result" || got.Meta["backend"] != "local" {
		t.Fatalf("result = %+v", got)
	}
}

func TestBuiltinProviderPreservesScopedErrors(t *testing.T) {
	provider := NewBuiltinProvider("local", "analysis", []string{"one"}, func(context.Context, Request) error {
		return errors.New("failed")
	})
	if _, err := provider.Execute(context.Background(), Request{}); err == nil || !strings.Contains(err.Error(), "analysis: builtin backend \"local\" requires a local output path") {
		t.Fatalf("missing output error = %v", err)
	}
	_, err := provider.Execute(context.Background(), Request{Output: storage.OutputTarget{LocalPath: "/tmp/result"}})
	if err == nil || !strings.Contains(err.Error(), "analysis: builtin backend \"local\" execution failed: failed") {
		t.Fatalf("execution error = %v", err)
	}
}

// Callers may reorder their discovery results. Neither a read nor the presence
// of a graphics card changes the registration order or type of a CPU route.
func TestBuiltinRegistryKeepsCPUChoiceAfterDiscovery(t *testing.T) {
	r := New()
	first := NewBuiltinProvider("first", "local", []string{"tone", "crop"}, nil)
	second := NewBuiltinProvider("second", "local", []string{"tone"}, nil)
	for _, p := range []Provider{first, second} {
		if err := r.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	names, all, candidates := r.Operations(), r.All(), r.Providers("tone")
	if len(names) != 2 || names[0] != "crop" || names[1] != "tone" || len(all) != 2 || len(candidates) != 2 {
		t.Fatalf("%v %v %v", names, all, candidates)
	}
	all[0], candidates[0], names[0] = second, second, "bad"
	if r.Operations()[0] != "crop" || r.All()[0] != first || r.Providers("tone")[0] != first {
		t.Fatal("caller changed discovery order")
	}
	for _, name := range []string{"first", "second"} {
		s, err := r.SelectProvider(t.Context(), SelectRequest{Operation: "tone", ModelBackend: name, GPUViable: true})
		if err != nil || s.Provider.Name() != name || s.Tier != TierLocalCPU {
			t.Fatalf("selected %v: %v", s, err)
		}
	}
	a := first.Availability(t.Context())
	if !a.Available || !strings.Contains(a.Detail, first.Name()) || a.Provision == "" || !first.Available(t.Context()) || first.GPUCapable() || first.IsCloud() {
		t.Fatalf("inconsistent CPU provisioning %v", a)
	}
}
