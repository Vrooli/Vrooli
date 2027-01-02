package catalogcoverage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"react-component-library/internal/gates"
)

func TestGateScopeCarriesTheEnvironmentsStoryMeasurements(t *testing.T) {
	env := GateEnvironment{StoryMeasurements: func(libraryID, version string) (map[string]gates.StoryMeasurement, error) {
		return map[string]gates.StoryMeasurement{"default": {Drawn: libraryID + "@" + version}}, nil
	}}
	scope := gateScope(context.Background(), t.TempDir(), nil, nil, env)
	measured, err := scope.StoryMeasurements("rcl:Panel", "1.0.0")
	require.NoError(t, err)
	require.Equal(t, "rcl:Panel@1.0.0", measured["default"].Drawn, "every evidence path hands the gates the same measurement reader")
	require.Nil(t, gateScope(context.Background(), t.TempDir(), nil, nil, GateEnvironment{}).StoryMeasurements, "a run with no reader measures nothing; a claim that needs a measurement reads as unverified")
}
