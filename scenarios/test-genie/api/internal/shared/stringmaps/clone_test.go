package stringmaps

import "testing"

func TestCloneNonEmpty(t *testing.T) {
	t.Run("nil and empty inputs normalize to nil", func(t *testing.T) {
		if CloneNonEmpty(nil) != nil {
			t.Fatal("nil input should remain nil")
		}
		if CloneNonEmpty(map[string]string{}) != nil {
			t.Fatal("empty input should normalize to nil")
		}
	})

	t.Run("copy is independent in both directions", func(t *testing.T) {
		input := map[string]string{"key": "original"}
		copy := CloneNonEmpty(input)
		copy["key"] = "copy changed"
		copy["added"] = "copy only"
		if input["key"] != "original" {
			t.Fatalf("copy mutation changed input: %#v", input)
		}
		if _, ok := input["added"]; ok {
			t.Fatalf("copy insertion changed input: %#v", input)
		}

		input["key"] = "input changed"
		if copy["key"] != "copy changed" {
			t.Fatalf("input mutation changed copy: %#v", copy)
		}
	})
}
