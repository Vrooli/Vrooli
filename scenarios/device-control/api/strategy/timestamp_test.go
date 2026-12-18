package strategy_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// A zero time.Time with `omitempty` is not omitted by encoding/json, so it
// serializes as "0001-01-01T00:00:00Z" — which a freshness check reads as a very
// old but real observation. Every observation-time field on the wire contract is
// therefore a *time.Time. This guard fails if a struct reintroduces a bare
// time.Time with omitempty.
func TestContractObservationTimesNeverSerializeAsZero(t *testing.T) {
	for name, value := range map[string]any{
		"DeviceTransport": strategy.DeviceTransport{},
		"PropertyValue":   strategy.PropertyValue{},
		"SensorReading":   strategy.SensorReading{},
	} {
		encoded, err := json.Marshal(value)
		require.NoError(t, err, name)
		require.NotContains(t, string(encoded), "0001-01-01", name)
	}
}

// TimePtr omits the zero time and keeps a real one, so an unobserved field is
// absent while an observed timestamp survives.
func TestTimePtrOmitsZeroAndKeepsRealTimes(t *testing.T) {
	require.Nil(t, strategy.TimePtr(time.Time{}))
	real := strategy.TimePtr(time.Now().UTC())
	require.NotNil(t, real)
	require.False(t, real.IsZero())
}
