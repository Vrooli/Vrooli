package aisearch

import "testing"

func TestRetargetProjectionReuseRequiresMatchingVerifiedSourceRecipe(t *testing.T) {
	source := validEmbeddingRecipeInput()
	source.Dimensions = 768
	source.Truncation = RejectEmbeddingOverflow
	source.Projection = "none"
	target := source
	target.Projection = CenteredPrefix768Projection
	target.Dimensions = 512
	metadata := func(input EmbeddingRecipeInput) EmbeddingMetadata {
		t.Helper()
		recipe, err := NewEmbeddingRecipe(input)
		if err != nil {
			t.Fatal(err)
		}
		return EmbeddingMetadata{Role: "embedding.default", Model: input.ModelID, Dimensions: input.Dimensions,
			RecipeID: recipe.ID(), RecipeCanonical: string(recipe.Canonical())}
	}
	newMeta := metadata(target)
	for _, tc := range []struct {
		name   string
		change func(*EmbeddingRecipeInput)
		want   bool
	}{
		{"exact source", nil, true},
		{"different prefix", func(s *EmbeddingRecipeInput) { s.DocumentInstruction = "changed" }, false},
		{"different overflow policy", func(s *EmbeddingRecipeInput) { s.Truncation = "truncate-tail" }, false},
		{"quantized source", func(s *EmbeddingRecipeInput) { s.OutputQuantization = "int8" }, false},
		{"unknown build", func(s *EmbeddingRecipeInput) { s.RuntimeBuild = "unverified" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := source
			if tc.change != nil {
				tc.change(&input)
			}
			plan := PlanEmbeddingRetarget(metadata(input), newMeta, nil)
			if plan.Compatibility != RetargetIncompatibleShape || plan.ProjectionReuse == nil || plan.ProjectionReuse.Compatible != tc.want {
				t.Fatalf("projection preview: %+v, reuse=%+v", plan, plan.ProjectionReuse)
			}
		})
	}
	unknown := PlanEmbeddingRetarget(EmbeddingMetadata{Role: "embedding.default", Model: source.ModelID, Dimensions: 768}, newMeta, nil)
	if unknown.ProjectionReuse == nil || unknown.ProjectionReuse.Compatible {
		t.Fatalf("legacy generation without provenance can qualify for replay: %+v", unknown)
	}
}

// TestPlanEmbeddingRetargetClassifiesIncompatibleShape [REQ:REQ-P1-018]
func TestPlanEmbeddingRetargetClassifiesIncompatibleShape(t *testing.T) {
	plan := PlanEmbeddingRetarget(
		EmbeddingMetadata{Role: "embedding.default", Model: "old-model", Dimensions: fixtureEmbeddingDimensions, PolicySchemaVersion: "old"},
		EmbeddingMetadata{Role: "embedding.default", Model: "new-model", Dimensions: 2345, PolicySchemaVersion: "new"},
		[]string{"qdrant:docs", "postgres:items.embedding"},
	)
	if plan.Compatibility != RetargetIncompatibleShape {
		t.Fatalf("compatibility = %q", plan.Compatibility)
	}
	if plan.RequiredAction == "" || plan.ApplySafety == "" {
		t.Fatalf("plan must carry action and safety status: %+v", plan)
	}
}

func TestPlanEmbeddingRetargetClassifiesSameDimensionModelChange(t *testing.T) {
	plan := PlanEmbeddingRetarget(
		EmbeddingMetadata{Role: "embedding.default", Model: "old-model", Dimensions: fixtureEmbeddingDimensions},
		EmbeddingMetadata{Role: "embedding.default", Model: "new-model", Dimensions: fixtureEmbeddingDimensions},
		nil,
	)
	if plan.Compatibility != RetargetReembed {
		t.Fatalf("compatibility = %q", plan.Compatibility)
	}
}

func TestPlanEmbeddingRetargetClassifiesUnchangedMetadata(t *testing.T) {
	meta := EmbeddingMetadata{Role: "embedding.default", Model: "same-model", Dimensions: fixtureEmbeddingDimensions, PolicySchemaVersion: "same"}
	plan := PlanEmbeddingRetarget(meta, meta, nil)
	if plan.Compatibility != RetargetNoop {
		t.Fatalf("compatibility = %q", plan.Compatibility)
	}
	if plan.RequiredAction != "none" {
		t.Fatalf("required_action = %q", plan.RequiredAction)
	}
}

func TestPlanEmbeddingRetargetTreatsCanonicalRecipeChangeAsReembed(t *testing.T) {
	oldMeta := EmbeddingMetadata{Role: "embedding.default", Model: "same-model", Dimensions: fixtureEmbeddingDimensions, PolicySchemaVersion: "v1", RecipeID: "sha256:old", RecipeCanonical: `{"id":"old"}`}
	newMeta := oldMeta
	newMeta.RecipeID = "sha256:new"
	newMeta.RecipeCanonical = `{"id":"new"}`
	plan := PlanEmbeddingRetarget(oldMeta, newMeta, nil)
	if plan.Compatibility != RetargetReembed {
		t.Fatalf("changed immutable recipe must require re-embedding, got %+v", plan)
	}
}

func TestPlanEmbeddingRetargetForStoresIncludesPgvectorDetails(t *testing.T) {
	plan := PlanEmbeddingRetargetForStores(
		EmbeddingMetadata{Role: "embedding.default", Model: "old-model", Dimensions: fixtureEmbeddingDimensions},
		EmbeddingMetadata{Role: "embedding.default", Model: "new-model", Dimensions: 2345},
		[]EmbeddingStore{
			NewQdrantEmbeddingStore("docs"),
			NewPgvectorEmbeddingStore("items", "id", "embedding"),
		},
	)
	if len(plan.AffectedStores) != 2 {
		t.Fatalf("AffectedStores = %#v", plan.AffectedStores)
	}
	if len(plan.StoreDetails) != 2 {
		t.Fatalf("StoreDetails = %#v", plan.StoreDetails)
	}
	pg := plan.StoreDetails[1]
	if pg.Kind != EmbeddingStorePgvector || pg.ID != "postgres:items.embedding" || pg.MetadataTable != DefaultPgvectorMetadataTable {
		t.Fatalf("pgvector store detail = %#v", pg)
	}
	if plan.Compatibility != RetargetIncompatibleShape {
		t.Fatalf("compatibility = %q", plan.Compatibility)
	}
}

func TestPgvectorMetadataForColumnDeclaresRequiredRetargetFields(t *testing.T) {
	pattern := PgvectorMetadataForColumn("items", "id", "embedding")
	want := []string{
		"embedding_role",
		"embedding_model",
		"embedding_dimensions",
		"embedding_policy_schema_version",
		"source_content_hash",
		"generated_at",
	}
	if len(pattern.RequiredFields) != len(want) {
		t.Fatalf("RequiredFields = %#v", pattern.RequiredFields)
	}
	for i := range want {
		if pattern.RequiredFields[i] != want[i] {
			t.Fatalf("RequiredFields[%d] = %q, want %q", i, pattern.RequiredFields[i], want[i])
		}
	}
	if pattern.MetadataTable != DefaultPgvectorMetadataTable {
		t.Fatalf("MetadataTable = %q", pattern.MetadataTable)
	}
}
