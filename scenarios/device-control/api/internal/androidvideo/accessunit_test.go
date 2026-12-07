package androidvideo

import (
	"bytes"
	"errors"
	"testing"
)

func TestAccessUnitAssemblerGroupsSlicesAndHeaders(t *testing.T) {
	a := NewAccessUnitAssembler(256)
	for _, nal := range [][]byte{{0x67, 0x42}, {0x68, 0xce}, {0x65, 0x80}, {0x65, 0x40}} {
		unit, err := a.Push(nal)
		if err != nil || unit != nil {
			t.Fatalf("early unit: %#v %v", unit, err)
		}
	}
	unit, err := a.Push([]byte{0x41, 0x80})
	if err != nil || unit == nil || !unit.Keyframe {
		t.Fatalf("IDR: %#v %v", unit, err)
	}
	want := []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0, 0, 1, 0x68, 0xce, 0, 0, 0, 1, 0x65, 0x80, 0, 0, 0, 1, 0x65, 0x40}
	if !bytes.Equal(unit.AnnexB, want) {
		t.Fatalf("IDR bytes %x", unit.AnnexB)
	}
	last, err := a.Flush()
	if err != nil || last == nil || last.Keyframe || !bytes.Equal(last.AnnexB, []byte{0, 0, 0, 1, 0x41, 0x80}) {
		t.Fatalf("last: %#v %v", last, err)
	}
}

func TestAccessUnitAssemblerRefusesIncompleteOrUnsupportedInput(t *testing.T) {
	for _, nal := range [][]byte{nil, {0x80}, {0x65}, {0x41, 0x40}, {0x62, 0x80}, {0x73, 0x80}} {
		if _, err := NewAccessUnitAssembler(64).Push(nal); !errors.Is(err, ErrUnsupportedH264) {
			t.Fatalf("input %x: %v", nal, err)
		}
	}
	a := NewAccessUnitAssembler(6)
	if _, err := a.Push([]byte{0x67, 0x42}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Push([]byte{0x65, 0x80}); !errors.Is(err, ErrUnsupportedH264) {
		t.Fatalf("oversized: %v", err)
	}
	if _, err := a.Flush(); !errors.Is(err, ErrUnsupportedH264) {
		t.Fatalf("prefix only: %v", err)
	}
}
