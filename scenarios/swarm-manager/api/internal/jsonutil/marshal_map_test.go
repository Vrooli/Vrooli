package jsonutil

import "testing"

func TestMarshalMapToString(t *testing.T) {
	t.Run("nil and empty maps produce no attachment", func(t *testing.T) {
		if got := MarshalMapToString[string, int](nil); got != "" {
			t.Fatalf("nil map = %q, want empty string", got)
		}
		if got := MarshalMapToString(map[string]int{}); got != "" {
			t.Fatalf("empty map = %q, want empty string", got)
		}
	})

	t.Run("valid values produce compact JSON", func(t *testing.T) {
		got := MarshalMapToString(map[string]int{"count": 2})
		if got != `{"count":2}` {
			t.Fatalf("encoded value = %q, want compact JSON", got)
		}
	})

	t.Run("encoding errors produce no attachment", func(t *testing.T) {
		got := MarshalMapToString(map[string]any{"invalid": make(chan int)})
		if got != "" {
			t.Fatalf("encoding error result = %q, want empty string", got)
		}
	})
}
