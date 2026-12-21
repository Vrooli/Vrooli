package review

import (
	"context"
	"github.com/stretchr/testify/require"
	"io"
	"testing"
)

func TestPending(t *testing.T) {
	for _, tc := range []struct {
		data    string
		count   int
		invalid bool
	}{
		{`{"items":[{"can_close":true},{"can_close":false}]}`, 1, false},
		{`{"items":[]}`, 0, false},
		{`{"items":[{}]}`, 0, true},
		{`{}`, 0, true},
	} {
		s := Support{Owner: "/owner", Worker: func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
			require.Equal(t, []string{"--owner", "/owner", "list", "--json"}, args)
			return []byte(tc.data), nil
		}}
		count, err := s.Pending(context.Background())
		require.Equal(t, tc.invalid, err != nil)
		require.Equal(t, tc.count, count)
	}
}
