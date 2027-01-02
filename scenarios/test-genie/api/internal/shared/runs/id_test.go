package runs

import "testing"

func TestValidRunID(t *testing.T) {
	for _, id := range []string{"20261207-123456-a1b2c3d4", "20260230-999999-ffffffff"} {
		if !ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = false", id)
		}
	}
	for _, id := range []string{"", "20261207-123456-A1B2C3D4", "../latest", "20261207-12345-a1b2c3d4"} {
		if ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = true", id)
		}
	}
}
