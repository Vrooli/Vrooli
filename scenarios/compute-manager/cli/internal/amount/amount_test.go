package amount

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseIsExact(t *testing.T) {
	for in, want := range map[string]int64{"50": 50_000_000, "12.5": 12_500_000, "0.000001": 1, "0": 0} {
		m, err := Parse(in, "usd")
		require.NoError(t, err)
		require.Equal(t, want, m.Micros)
		require.Equal(t, "USD", m.Currency)
	}
	for _, bad := range []string{"", "-5", "1e3", "1/2", "$5", "1,000", "0.0000001", "99999999999999999999", "1.2.3"} {
		_, err := Parse(bad, "USD")
		require.Error(t, err, bad)
	}
	_, err := Parse("5", "dollars")
	require.Error(t, err)
}
