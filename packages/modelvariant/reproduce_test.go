package modelvariant

import (
	"strings"
	"testing"
)

func validReproductionManifest() ReproductionManifest {
	return ReproductionManifest{
		Schema:   ReproductionSchema,
		Kind:     "abliterate",
		Engine:   "heretic",
		Modifier: "directional",
		Scorers:  []ReproductionScorer{{Name: "slop"}, {Name: "refusal"}},
		Prompts:  ReproductionPrompts{Count: 4, Digest: strings.Repeat("a", 64)},
		Base: ReproductionBase{
			Source: "/models/base",
			Files:  []FilePin{{Path: "/models/base/config.json", SHA256: strings.Repeat("b", 64), Bytes: 1024}},
		},
		Environment: map[string]any{"python": "3.12", "torch": "2.9", "transformers": "5.26"},
		Digest:      strings.Repeat("c", 64),
	}
}

func TestValidateReproductionManifest(t *testing.T) {
	if err := ValidateReproductionManifest(validReproductionManifest()); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}

func TestReproductionManifestFailsClosedOnARA(t *testing.T) {
	manifest := validReproductionManifest()
	manifest.Modifier = "ara"
	if err := ValidateReproductionManifest(manifest); err == nil {
		t.Fatal("manifest naming unimplemented ara was accepted")
	}
}

func TestReproductionManifestRequiresBasePins(t *testing.T) {
	manifest := validReproductionManifest()
	manifest.Base.Files = nil
	if err := ValidateReproductionManifest(manifest); err == nil {
		t.Fatal("manifest without base file pins was accepted")
	}
}
