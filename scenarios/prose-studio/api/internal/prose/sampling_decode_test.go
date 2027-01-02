package prose

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecodeProseRejectsTrailingModelTokenOrSuffix(t *testing.T) {
	for _, trailing := range []string{"<end_of_turn>", "</s>", "<|im_end|>", "<div>", "<unknown>", "<end_of_turn><div>", " extra prose", "<", ` "second"`} {
		_, _, err := decodeCandidates(GatewayRequest{K: 1, Strategy: samplerDirect}, `"synthetic prose"`+trailing)
		require.Error(t, err, trailing)
	}
}

func TestDecodeStructuredRejectsTrailingTokenAndGarbage(t *testing.T) {
	req := GatewayRequest{K: 1, SchemaJSON: outlineSchema, Strategy: samplerDirect}
	for _, trailing := range []string{"<end_of_turn>", "<div>", ` {"a":1}`} {
		_, _, err := decodeCandidates(req, `[{"intent":"a","summary":"b","target_words":2}]`+trailing)
		require.Error(t, err, trailing)
	}
}

func TestUnquoteModelText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain prose unchanged", "In this town, nobody smiles.", "In this town, nobody smiles."},
		{"wrapped string literal is unwrapped", `"In this town, nobody smiles.\nAt eight the sirens wail."`, "In this town, nobody smiles.\nAt eight the sirens wail."},
		{"unbalanced quote left alone", `"In this town, nobody smiles.`, `"In this town, nobody smiles.`},
		{"non-string json left alone", `["a","b"]`, `["a","b"]`},
		{"empty inner left alone", `""`, `""`},
	}
	for _, tc := range cases {
		if got := unquoteModelText(tc.in); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}
