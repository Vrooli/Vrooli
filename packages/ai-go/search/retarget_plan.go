package aisearch

import "strings"

type EmbeddingMetadata struct {
	Role                string `json:"role"`
	Model               string `json:"model"`
	Dimensions          int    `json:"dimensions"`
	PolicySchemaVersion string `json:"policy_schema_version,omitempty"`
	RecipeID            string `json:"recipe_id,omitempty"`
	RecipeCanonical     string `json:"recipe_canonical,omitempty"`
}

type EmbeddingStoreKind string

const (
	EmbeddingStoreQdrant   EmbeddingStoreKind = "qdrant"
	EmbeddingStorePgvector EmbeddingStoreKind = "pgvector"
)

type EmbeddingStore struct {
	ID              string             `json:"id"`
	Kind            EmbeddingStoreKind `json:"kind"`
	Collection      string             `json:"collection,omitempty"`
	Table           string             `json:"table,omitempty"`
	EntityIDColumn  string             `json:"entity_id_column,omitempty"`
	EmbeddingColumn string             `json:"embedding_column,omitempty"`
	MetadataTable   string             `json:"metadata_table,omitempty"`
}

type PgvectorMetadataPattern struct {
	Table           string   `json:"table"`
	EntityIDColumn  string   `json:"entity_id_column"`
	EmbeddingColumn string   `json:"embedding_column"`
	MetadataTable   string   `json:"metadata_table"`
	RequiredFields  []string `json:"required_fields"`
}

type RetargetCompatibility string

const (
	RetargetNoop              RetargetCompatibility = "compatible_noop"
	RetargetReembed           RetargetCompatibility = "compatible_reembed"
	RetargetIncompatibleShape RetargetCompatibility = "incompatible_shape"
)

type RetargetPlan struct {
	Role            string                `json:"role"`
	Old             EmbeddingMetadata     `json:"old"`
	New             EmbeddingMetadata     `json:"new"`
	Compatibility   RetargetCompatibility `json:"compatibility"`
	RequiredAction  string                `json:"required_action"`
	ApplySafety     string                `json:"apply_safety_status"`
	AffectedStores  []string              `json:"affected_stores,omitempty"`
	StoreDetails    []EmbeddingStore      `json:"affected_store_details,omitempty"`
	ProjectionReuse *ProjectionReuseCheck `json:"projection_reuse,omitempty"`
}

// ProjectionReuseCheck describes recipe compatibility for a vector-only replay.
// A positive result still requires the owner to verify its stored vectors.
type ProjectionReuseCheck struct {
	Compatible bool   `json:"compatible"`
	Reason     string `json:"reason"`
}

func PlanEmbeddingRetarget(oldMeta, newMeta EmbeddingMetadata, stores []string) RetargetPlan {
	role := strings.TrimSpace(newMeta.Role)
	if role == "" {
		role = strings.TrimSpace(oldMeta.Role)
	}
	plan := RetargetPlan{
		Role:           role,
		Old:            normalizeEmbeddingMetadata(oldMeta),
		New:            normalizeEmbeddingMetadata(newMeta),
		AffectedStores: append([]string{}, stores...),
		ApplySafety:    "shadow-only apply; live collections are never written directly and cutover requires a passing evaluation compare",
	}
	switch {
	case plan.Old.Model == plan.New.Model &&
		plan.Old.Dimensions == plan.New.Dimensions &&
		plan.Old.Role == plan.New.Role &&
		plan.Old.PolicySchemaVersion == plan.New.PolicySchemaVersion &&
		plan.Old.RecipeID == plan.New.RecipeID &&
		plan.Old.RecipeCanonical == plan.New.RecipeCanonical:
		plan.Compatibility = RetargetNoop
		plan.RequiredAction = "none"
	case plan.Old.Dimensions == plan.New.Dimensions:
		plan.Compatibility = RetargetReembed
		plan.RequiredAction = "reembed affected stores before serving mixed vector spaces"
	default:
		plan.Compatibility = RetargetIncompatibleShape
		plan.RequiredAction = "create shadow storage with the new dimensions, reembed, validate, then cut over"
		plan.ProjectionReuse = checkProjectionReuse(plan.Old, plan.New)
	}
	return plan
}

func checkProjectionReuse(old, next EmbeddingMetadata) *ProjectionReuseCheck {
	target, err := EmbeddingRecipeFromCanonical([]byte(next.RecipeCanonical), next.RecipeID)
	if err != nil {
		return nil
	}
	destination, _ := target.Input()
	if destination.Projection != CenteredPrefix768Projection {
		return nil
	}
	refuse := func(reason string) *ProjectionReuseCheck {
		return &ProjectionReuseCheck{Reason: reason}
	}
	original, err := EmbeddingRecipeFromCanonical([]byte(old.RecipeCanonical), old.RecipeID)
	if err != nil {
		return refuse("source generation lacks a verified canonical recipe")
	}
	source, _ := original.Input()
	if old.Role == "" || old.Role != next.Role || old.PolicySchemaVersion != next.PolicySchemaVersion ||
		old.Model != source.ModelID || next.Model != destination.ModelID ||
		old.Dimensions != source.Dimensions || next.Dimensions != destination.Dimensions {
		return refuse("generation metadata differs from the canonical recipe or role")
	}
	if source.Dimensions != 768 || (source.Projection != "" && source.Projection != "none") ||
		destination.Dimensions < 2 || destination.Dimensions >= 768 || source.OutputDType != "float32" ||
		(source.OutputQuantization != "" && source.OutputQuantization != "none") {
		return refuse("projection requires unprojected and unquantized 768-coordinate float32 source vectors")
	}
	for _, value := range []string{source.TokenizerRevision, source.RuntimeBuild, source.Precision, source.Pooling,
		source.Normalization, source.Truncation, source.ChunkerVersion, source.ComposerVersion} {
		switch strings.ToLower(value) {
		case "", "unknown", "unverified", "qualification-pending":
			return refuse("source encoding recipe contains unresolved evidence")
		}
	}
	source.Dimensions, source.Projection = destination.Dimensions, destination.Projection
	if source != destination {
		return refuse("encoding recipes differ beyond projection and dimensions")
	}
	return &ProjectionReuseCheck{Compatible: true, Reason: "recipes match apart from projection and dimensions; verify stored vector provenance before a shadow replay"}
}

func PlanEmbeddingRetargetForStores(oldMeta, newMeta EmbeddingMetadata, stores []EmbeddingStore) RetargetPlan {
	normalizedStores := normalizeEmbeddingStores(stores)
	ids := make([]string, 0, len(normalizedStores))
	for _, store := range normalizedStores {
		if store.ID != "" {
			ids = append(ids, store.ID)
		}
	}
	plan := PlanEmbeddingRetarget(oldMeta, newMeta, ids)
	plan.StoreDetails = normalizedStores
	return plan
}

func NewQdrantEmbeddingStore(collection string) EmbeddingStore {
	collection = strings.TrimSpace(collection)
	return EmbeddingStore{
		ID:         "qdrant:" + collection,
		Kind:       EmbeddingStoreQdrant,
		Collection: collection,
	}
}

func NewPgvectorEmbeddingStore(table, entityIDColumn, embeddingColumn string) EmbeddingStore {
	table = strings.TrimSpace(table)
	entityIDColumn = strings.TrimSpace(entityIDColumn)
	embeddingColumn = strings.TrimSpace(embeddingColumn)
	return EmbeddingStore{
		ID:              "postgres:" + table + "." + embeddingColumn,
		Kind:            EmbeddingStorePgvector,
		Table:           table,
		EntityIDColumn:  entityIDColumn,
		EmbeddingColumn: embeddingColumn,
		MetadataTable:   DefaultPgvectorMetadataTable,
	}
}

const DefaultPgvectorMetadataTable = "embedding_metadata"

var PgvectorRequiredMetadataFields = []string{
	"embedding_role",
	"embedding_model",
	"embedding_dimensions",
	"embedding_policy_schema_version",
	"source_content_hash",
	"generated_at",
}

func PgvectorMetadataForColumn(table, entityIDColumn, embeddingColumn string) PgvectorMetadataPattern {
	return PgvectorMetadataPattern{
		Table:           strings.TrimSpace(table),
		EntityIDColumn:  strings.TrimSpace(entityIDColumn),
		EmbeddingColumn: strings.TrimSpace(embeddingColumn),
		MetadataTable:   DefaultPgvectorMetadataTable,
		RequiredFields:  append([]string{}, PgvectorRequiredMetadataFields...),
	}
}

func normalizeEmbeddingMetadata(meta EmbeddingMetadata) EmbeddingMetadata {
	meta.Role = strings.TrimSpace(meta.Role)
	meta.Model = strings.TrimSpace(meta.Model)
	meta.PolicySchemaVersion = strings.TrimSpace(meta.PolicySchemaVersion)
	meta.RecipeID = strings.TrimSpace(meta.RecipeID)
	meta.RecipeCanonical = strings.TrimSpace(meta.RecipeCanonical)
	return meta
}

func normalizeEmbeddingStores(stores []EmbeddingStore) []EmbeddingStore {
	out := make([]EmbeddingStore, 0, len(stores))
	for _, store := range stores {
		store.ID = strings.TrimSpace(store.ID)
		store.Collection = strings.TrimSpace(store.Collection)
		store.Table = strings.TrimSpace(store.Table)
		store.EntityIDColumn = strings.TrimSpace(store.EntityIDColumn)
		store.EmbeddingColumn = strings.TrimSpace(store.EmbeddingColumn)
		store.MetadataTable = strings.TrimSpace(store.MetadataTable)
		if store.ID == "" {
			switch store.Kind {
			case EmbeddingStoreQdrant:
				store.ID = "qdrant:" + store.Collection
			case EmbeddingStorePgvector:
				store.ID = "postgres:" + store.Table + "." + store.EmbeddingColumn
			}
		}
		if store.Kind == EmbeddingStorePgvector && store.MetadataTable == "" {
			store.MetadataTable = DefaultPgvectorMetadataTable
		}
		out = append(out, store)
	}
	return out
}
