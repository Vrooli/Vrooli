package prose

import "testing"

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
