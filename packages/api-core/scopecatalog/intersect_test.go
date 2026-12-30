package scopecatalog

import (
	"reflect"
	"testing"
)

// The one attenuation primitive: keep only the requested entries the ceiling
// covers, so a narrower ceiling can never become wider authority.
func TestIntersectScopesKeepsOnlyCoveredEntries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ceiling   []string
		requested []string
		want      []string
	}{
		{name: "exact", ceiling: []string{"demo:read"}, requested: []string{"demo:read"}, want: []string{"demo:read"}},
		{name: "wildcard ceiling", ceiling: []string{"demo:*"}, requested: []string{"demo:write", "other:read"}, want: []string{"demo:write"}},
		{name: "effect wildcard ceiling", ceiling: []string{"*:read"}, requested: []string{"demo:read", "demo:write"}, want: []string{"demo:read"}},
		{name: "narrower request never widens", ceiling: []string{"demo:read"}, requested: []string{"demo:write"}, want: nil},
		{name: "blank and whitespace dropped", ceiling: []string{"*"}, requested: []string{"", "  ", "demo:read"}, want: []string{"demo:read"}},
		{name: "empty request", ceiling: []string{"*"}, requested: nil, want: nil},
		{name: "order preserved", ceiling: []string{"*"}, requested: []string{"b:write", "a:read"}, want: []string{"b:write", "a:read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IntersectScopes(tc.ceiling, tc.requested); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("IntersectScopes(%v, %v) = %v, want %v", tc.ceiling, tc.requested, got, tc.want)
			}
		})
	}
}

// Attenuate is the canonical three-layer ceiling. A nil layer does not narrow;
// an explicit empty layer grants nothing; the result is covered by every layer
// and de-duplicated.
func TestAttenuateAppliesEveryLayerAndNeverWidens(t *testing.T) {
	account := []string{"demo:*", "other:read"}
	profile := []string{"demo:read", "demo:write"}
	for _, tc := range []struct {
		name                       string
		account, profile, requestd []string
		want                       []string
	}{
		{name: "intersection of all three", account: account, profile: profile, requestd: []string{"demo:read", "demo:destructive"}, want: []string{"demo:read"}},
		{name: "nil request falls back to profile", account: account, profile: profile, want: []string{"demo:read", "demo:write"}},
		{name: "explicit empty request grants nothing", account: account, profile: profile, requestd: []string{}, want: []string{}},
		{name: "nil profile does not narrow", account: account, requestd: []string{"other:read"}, want: []string{"other:read"}},
		{name: "request outside account is dropped", account: []string{"demo:read"}, requestd: []string{"demo:write"}, want: []string{}},
		{name: "duplicates collapse", account: []string{"*"}, requestd: []string{"a:read", "a:read"}, want: []string{"a:read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Attenuate(tc.account, tc.profile, tc.requestd); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Attenuate(%v, %v, %v) = %v, want %v", tc.account, tc.profile, tc.requestd, got, tc.want)
			}
		})
	}
}
