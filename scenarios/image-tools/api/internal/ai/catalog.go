// Package ai resolves model-backed tools against installed providers and
// builds the runners registered with the job manager. Selection, execution
// and output review share the owning request and its admission limits.
package ai

import (
	"sort"

	"image-tools/internal/capability"
)

// Op is one AI operation, projected from its capability manifest. The manifest is
// the declaration of record; this view adds the execution-shaped accessors the
// engine and discovery need, derived from the declared ports so a port change
// cannot leave a stale flag behind.
type Op struct {
	Name          string
	Family        string
	Summary       string
	RequiresImage bool
	RequiresMask  bool
	// RequiresReference is true when the op needs a second image that supplies
	// what to transfer (the face for face_swap). It is the image port named
	// "reference"; the first image port is still the one being edited. An op may
	// also take a reference as an option (a character for pose_generate); then it
	// is accepted but not required.
	RequiresReference bool
	PromptDriven      bool
}

// catalog is the AI engine's membership: every manifest whose declared engine is
// the AI job lane. There is no second list — adding an operation to this engine
// is setting engine=ai on its manifest, and the conformance test proves the
// runner set agrees with it.
var catalog = func() map[string]Op {
	ops := capability.ByEngine(capability.EngineAI)
	m := make(map[string]Op, len(ops))
	for _, manifest := range ops {
		m[manifest.ID] = project(manifest)
	}
	return m
}()

// project derives the flags the engine reads from the operation's declared ports.
func project(m capability.Manifest) Op {
	op := Op{Name: m.ID, Family: string(m.Family), Summary: m.Summary}
	for _, in := range m.IO.Inputs {
		switch in.Kind {
		case "image":
			if in.Name == capability.ReferencePort {
				op.RequiresReference = in.Required
				continue
			}
			op.RequiresImage = in.Required
		case "mask":
			op.RequiresMask = in.Required
		case "text":
			op.PromptDriven = true
		}
	}
	return op
}

// Names returns the registered AI-op names in stable (sorted) order.
func Names() []string {
	names := make([]string, 0, len(catalog))
	for n := range catalog {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// List returns the AI-op catalog in stable order (for discovery).
func List() []Op {
	ops := make([]Op, 0, len(catalog))
	for _, n := range Names() {
		ops = append(ops, catalog[n])
	}
	return ops
}

// Get returns the op and whether it is a registered AI operation.
func Get(name string) (Op, bool) {
	o, ok := catalog[name]
	return o, ok
}

// Has reports whether name is a registered AI operation.
func Has(name string) bool {
	_, ok := catalog[name]
	return ok
}
