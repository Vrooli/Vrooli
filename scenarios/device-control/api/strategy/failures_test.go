package strategy_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestFailureOfExtractsTypedCodeThroughWrapping(t *testing.T) {
	base := strategy.NewFailureError(strategy.FailureDeviceLocked, "lock state is locked")
	wrapped := fmt.Errorf("precondition failed: %w", base)
	failure, ok := strategy.FailureOf(wrapped)
	require.True(t, ok)
	require.Equal(t, strategy.FailureDeviceLocked, failure.Code)
	require.Equal(t, "lock state is locked", failure.Message)
	require.True(t, errors.As(wrapped, new(*strategy.FailureError)))

	_, ok = strategy.FailureOf(errors.New("plain prose"))
	require.False(t, ok)
}
