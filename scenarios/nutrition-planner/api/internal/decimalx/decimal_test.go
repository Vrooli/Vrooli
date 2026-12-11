package decimalx

import (
	"encoding/json"
	"testing"
)

func TestCanonicalAndUnknown(t *testing.T) {
	for input, want := range map[string]string{"1.00": "1", "0.50": "0.5", "-2.25": "-2.25"} {
		d, err := Parse(input)
		if err != nil || d.String() != want {
			t.Fatalf("%s => %s, %v", input, d.String(), err)
		}
	}
	z := KnownInt(0)
	if z.IsUnknown() || !z.IsZero() || Unknown.String() != "unknown" {
		t.Fatal("unknown and zero must remain distinct")
	}
	got, err := Add(Unknown, z)
	if err != nil || !got.IsUnknown() {
		t.Fatal("unknown arithmetic must remain unknown")
	}
}

func TestRepeatingDivisionFormatsAndKeepsExactArithmetic(t *testing.T) {
	ratio, err := Div(KnownInt(2), KnownInt(3))
	if err != nil {
		t.Fatal(err)
	}
	if got := ratio.String(); got != "0.666666666666" {
		t.Fatalf("formatted ratio = %q", got)
	}
	if got := ratio.Display(6); got != "0.666666" {
		t.Fatalf("display ratio = %q", got)
	}
	recovered, err := Mul(ratio, KnownInt(3))
	if err != nil || recovered.String() != "2" {
		t.Fatalf("recovered ratio = %v, error %v", recovered, err)
	}
}

func TestParseValidationAndJSONRoundTrip(t *testing.T) {
	for _, input := range []string{"", "1.", ".5", "+1", "01", "1e3", "--1", "NaN"} {
		t.Run("invalid/"+input, func(t *testing.T) {
			if _, err := Parse(input); err == nil {
				t.Fatalf("Parse(%q) succeeded", input)
			}
		})
	}

	parsed, err := Parse("  unknown  ")
	if err != nil || !parsed.IsUnknown() {
		t.Fatalf("Parse unknown = %v, %v", parsed, err)
	}
	parsed, err = Parse("  -0.125  ")
	if err != nil || parsed.String() != "-0.125" {
		t.Fatalf("Parse trimmed decimal = %v, %v", parsed, err)
	}

	encoded, err := json.Marshal(parsed)
	if err != nil || string(encoded) != `"-0.125"` {
		t.Fatalf("MarshalJSON = %s, %v", encoded, err)
	}
	var decoded Decimal
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded.String() != parsed.String() {
		t.Fatalf("JSON round trip = %v, %v", decoded, err)
	}
	for _, input := range []string{`1`, `null`, `"bad"`} {
		var value Decimal
		if err := json.Unmarshal([]byte(input), &value); err == nil {
			t.Errorf("UnmarshalJSON(%s) succeeded", input)
		}
	}
}

func TestArithmeticAndComparison(t *testing.T) {
	a := mustParse(t, "7.5")
	b := mustParse(t, "2.5")
	for _, tc := range []struct {
		name string
		got  Decimal
		want string
	}{
		{"add", mustAdd(t, a, b), "10"},
		{"subtract", mustSub(t, a, b), "5"},
		{"multiply", mustMul(t, a, b), "18.75"},
		{"divide", mustDiv(t, a, b), "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.got.String(); got != tc.want {
				t.Fatalf("result = %q, want %q", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		a, b Decimal
		want int
	}{{a, b, 1}, {b, a, -1}, {a, a, 0}} {
		got, err := Compare(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Errorf("Compare(%s, %s) = %d, %v; want %d", tc.a, tc.b, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		a, b Decimal
		op   func(Decimal, Decimal) (Decimal, error)
	}{
		{"add unknown", Unknown, a, Add},
		{"subtract unknown", a, Unknown, Sub},
		{"multiply unknown", Unknown, Unknown, Mul},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.op(tc.a, tc.b)
			if err != nil || !got.IsUnknown() {
				t.Fatalf("unknown arithmetic = %v, %v", got, err)
			}
		})
	}
	if _, err := Compare(Unknown, a); err == nil {
		t.Fatal("Compare with unknown succeeded")
	}
	if got, err := Div(Unknown, b); err != nil || !got.IsUnknown() {
		t.Fatalf("Div with unknown numerator = %v, %v", got, err)
	}
	for _, divisor := range []Decimal{KnownInt(0), Unknown} {
		if got, err := Div(a, divisor); err == nil || !got.IsUnknown() {
			t.Errorf("Div by %s = %v, %v", divisor, got, err)
		}
	}
}

func TestRoundingCeilingAndDisplay(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{{"1.2", "2"}, {"-1.2", "-1"}, {"-2", "-2"}, {"0", "0"}} {
		d, err := Parse(tc.input)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Ceil(d)
		if err != nil || got.String() != tc.want {
			t.Errorf("Ceil(%s) = %s, %v; want %s", d, got, err, tc.want)
		}
	}
	if got, err := Ceil(Unknown); err == nil || !got.IsUnknown() {
		t.Fatalf("Ceil(unknown) = %s, %v", got, err)
	}

	d, _ := Parse("-1.239")
	for _, tc := range []struct {
		precision int
		want      string
	}{{2, "-1.23"}, {0, "-1"}, {-4, "-1"}} {
		if got := d.Display(tc.precision); got != tc.want {
			t.Errorf("Display(%d) = %q; want %q", tc.precision, got, tc.want)
		}
	}
	if got := Unknown.Display(3); got != "unknown" {
		t.Fatalf("unknown Display = %q", got)
	}
	third, err := Div(KnownInt(1), KnownInt(3))
	if err != nil {
		t.Fatal(err)
	}
	if got := third.RoundedString(4); got != "0.3333" {
		t.Errorf("RoundedString(4) = %q", got)
	}
	if got := third.RoundedString(0); got != "0" {
		t.Errorf("RoundedString(0) = %q", got)
	}
	if got := KnownInt(-2).RoundedString(4); got != "-2" {
		t.Errorf("integer RoundedString = %q", got)
	}
	if got := mustParse(t, "-0.1").RoundedString(0); got != "0" {
		t.Errorf("negative value rounded to zero = %q", got)
	}
	if got := Unknown.RoundedString(4); got != "unknown" {
		t.Errorf("unknown RoundedString = %q", got)
	}
}

func mustParse(t *testing.T, input string) Decimal {
	t.Helper()
	d, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func mustAdd(t *testing.T, a, b Decimal) Decimal {
	t.Helper()
	v, err := Add(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func mustSub(t *testing.T, a, b Decimal) Decimal {
	t.Helper()
	v, err := Sub(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func mustMul(t *testing.T, a, b Decimal) Decimal {
	t.Helper()
	v, err := Mul(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func mustDiv(t *testing.T, a, b Decimal) Decimal {
	t.Helper()
	v, err := Div(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
