package releases

import (
	"math"
	"testing"
)

func TestInvalidReleaseVersionCannotWrap(t *testing.T) {
	if nullIntPtr(-1).Valid || !nullIntPtr(math.MaxInt32).Valid {
		t.Fatal("unexpected profile version bounds")
	}
	if r := cloudTeardownReceiptProto(&CloudTeardownReceipt{SchemaVersion: -1}); r != nil {
		t.Fatal(r)
	}
}
