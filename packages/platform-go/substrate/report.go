package substrate

import "context"

// CatalogueEntry is one substrate kind as published data: the catalogue row
// plus its declared preference order. The catalogue is the answer to "what
// execution substrates exist?".
type CatalogueEntry struct {
	Order int `json:"order"`
	Substrate
}

// Report is one machine's own answer to "what substrates exist, what does this
// machine offer, and which providers are present?". It composes the three
// pieces the package keeps apart — catalogue (data), observations (probe) and
// machine profile — into a single queryable value.
type Report struct {
	Catalogue    []CatalogueEntry      `json:"catalogue"`
	Observations []Observation         `json:"observations"`
	Machine      Machine               `json:"machine"`
	Providers    []ProviderDeclaration `json:"providers"`
}

// BuildReport assembles the current substrate report.
func BuildReport(ctx context.Context) Report {
	catalogue := Catalogue()
	entries := make([]CatalogueEntry, 0, len(catalogue))
	for i, sub := range catalogue {
		entries = append(entries, CatalogueEntry{Order: i, Substrate: sub})
	}
	declarations := make([]ProviderDeclaration, 0)
	for _, provider := range Providers() {
		declarations = append(declarations, provider.Describe(ctx))
	}
	return Report{Catalogue: entries, Observations: Detect(), Machine: CurrentMachine(), Providers: declarations}
}

// CheckReport is the result of validating the catalogue's own integrity.
type CheckReport struct {
	OK       bool     `json:"ok"`
	Kinds    int      `json:"kinds"`
	Problems []string `json:"problems,omitempty"`
}

// Check validates the catalogue as data: every entry has a kind and a label, no
// kind is declared twice, and every "requires" edge resolves to a known kind.
// It is the checkable half of the operational surface — the model testing its
// own consistency, so a bad catalogue row fails here rather than at resolve
// time deep inside a scenario.
func Check() CheckReport {
	report := CheckReport{OK: true}
	seen := map[SubstrateKind]bool{}
	for _, sub := range catalogue {
		report.Kinds++
		if sub.Kind == "" {
			report.fail("a catalogue entry has no kind")
			continue
		}
		if seen[sub.Kind] {
			report.fail("duplicate substrate kind " + string(sub.Kind))
		}
		seen[sub.Kind] = true
		if sub.Label == "" {
			report.fail("substrate " + string(sub.Kind) + " has no label")
		}
		for _, required := range sub.Requires {
			if _, ok := Lookup(required); !ok {
				report.fail("substrate " + string(sub.Kind) + " requires unknown substrate " + string(required))
			}
		}
	}
	return report
}

func (r *CheckReport) fail(problem string) {
	r.OK = false
	r.Problems = append(r.Problems, problem)
}
