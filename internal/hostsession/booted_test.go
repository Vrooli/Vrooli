package hostsession

import (
	"testing"
	"time"
)

func TestBootedAtIsInThePastAndSteady(t *testing.T) {
	first, err := BootedAt()
	if err != nil {
		t.Fatal(err)
	}
	second, err := BootedAt()
	if err != nil {
		t.Fatal(err)
	}
	if !first.Before(time.Now()) || second.Sub(first).Abs() > 5*time.Second {
		t.Fatalf("booted at %s and at %s", first, second)
	}
}
