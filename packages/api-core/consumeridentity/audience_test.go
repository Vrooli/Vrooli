package consumeridentity

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestJWTAudienceForms(t *testing.T) {
	for encoded, want := range map[string]Audience{`"one"`: {"one"}, `["one","Two"]`: {"one", "Two"}} {
		var got Audience
		if err := json.Unmarshal([]byte(encoded), &got); err != nil || !slices.Equal(got, want) {
			t.Errorf("rejected %s", encoded)
		}
	}
	for _, invalid := range []string{`""`, `null`, `[]`, `{"aud":"one"}`, `["one",2]`, `["one",null]`, `" one"`} {
		var got Audience
		if json.Unmarshal([]byte(invalid), &got) == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}
