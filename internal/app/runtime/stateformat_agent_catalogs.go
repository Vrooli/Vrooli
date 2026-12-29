package runtimeapp

import (
	"reflect"

	"github.com/vrooli/cli-core/agentcatalog"
	"github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/cli-core/usagemode"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// agentCatalogSchemaDigest pins the stored shapes of the shared cli-core
// caches: the coding-role and live-model catalogs, the context-window records
// and the usage-mode file. A deliberate shape change must bump the store's
// write version and re-pin.
// `economics` on a role's model was added without a re-pin and went live as
// version 1 with the install of 24 December 2026, so version 1 includes it.
const agentCatalogSchemaDigest = "27c4243c76cfb4f324b8116634448d05e25e670ae5c1cec35379838d07b8c826"

// agentCatalogStatePaths are the cli-core caches that live inside the runtime
// home. A harness's own model cache (".codex/models_cache.json") sits in the
// user's home, outside this store.
const (
	agentCatalogContextWindowsPath = "state/vrooli/claude-code/model-context-windows.json"
	agentCatalogUsageModePath      = "state/vrooli/usage-mode/mode.json"
)

// agentCatalogsStateFormat describes the shared cli-core caches as a versioned
// store. Its types live in a separate module, so this descriptor is owned here
// with the rest of the root control plane's persistence declarations.
func agentCatalogsStateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[agentcatalog.CodingRoleCatalog](),
		reflect.TypeFor[agentcatalog.LiveModelCatalog](),
		reflect.TypeFor[agentcatalog.ModelResolution](),
		reflect.TypeFor[harness.ModelWindowRecord](),
		reflect.TypeFor[usagemode.File](),
		reflect.TypeFor[usagemode.LaunchMarker](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "agent-catalogs",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			agentcatalog.CodingRolePolicySchemaVersion,
			agentcatalog.LiveCatalogCurated,
			agentcatalog.ModelDiscoverySchemaVersion,
			agentcatalog.ModelSourceClaudeSubscription,
			agentcatalog.TokenWeightPolicyVersion,
			harness.WindowSourceClaudeStatusline,
			harness.WindowSourceCodexModelsCache,
			usagemode.ArmChallenger,
			usagemode.ArmIncumbent,
			usagemode.ExceptionExplicitModel,
			usagemode.ExceptionFullPower,
			usagemode.KindLearn,
			usagemode.KindSave,
			usagemode.UntilOff,
			usagemode.UntilTime,
			usagemode.UntilWindowReset,
		),
		StatePaths: []string{agentCatalogContextWindowsPath, agentCatalogUsageModePath},
	}, nil
}
