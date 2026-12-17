package auth

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnlockMethodsAcceptOnlyWhatTheirLockScreenTakes(t *testing.T) {
	cases := map[string]map[string]bool{
		MethodSwipe:    {"": true, "1234": false},
		MethodPIN:      {"1234": true, "0000000000000000": true, "123": false, "12a4": false, "00000000000000000": false},
		MethodNumeric:  {"1234": true, "abcd": false},
		MethodPassword: {"Ab c'9": true, "abc": false, " abcd": false, "abcd ": false, "cafés": false},
		MethodPattern:  {"1236": true, "147852369": true, "123": false, "1223": false, "1230": false},
	}
	for id, values := range cases {
		method, known := LookupUnlockMethod(id)
		require.True(t, known, id)
		for value, ok := range values {
			require.Equal(t, ok, method.Check([]byte(value)) == nil, "%s %q", id, value)
		}
	}
	_, known := LookupUnlockMethod(MethodBiometric)
	require.False(t, known)
	require.Equal(t, []string{MethodSwipe, MethodPIN, MethodPassword, MethodPattern}, func() (ids []string) {
		for _, method := range UnlockMethods() {
			ids = append(ids, method.ID)
		}
		return
	}())
}
