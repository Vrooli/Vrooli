package main

import (
	"slices"
	"testing"
	"unicode/utf16"
)

func TestConPTYEnvironmentBlock(t *testing.T) {
	env := foldConPTYEnvironment([]string{"z=", "Path=old", "=C:=C:\\work", "A_1=test", "A=日本語🚀=ok"}, map[string]string{"PATH": "C:\\Program Files\\Agent"})
	got, err := conPTYEnvironmentBlock(env)
	want := utf16.Encode([]rune("=C:=C:\\work\x00A=日本語🚀=ok\x00A_1=test\x00PATH=C:\\Program Files\\Agent\x00z=\x00\x00"))
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("block=%q err=%v", utf16.Decode(got), err)
	}
	empty, err := conPTYEnvironmentBlock(nil)
	if err != nil || !slices.Equal(empty, []uint16{0, 0}) {
		t.Fatalf("empty=%v err=%v", empty, err)
	}
	for _, bad := range []string{"", "NAME", "=bad", "K=v\x00EXTRA=yes"} {
		if _, err := conPTYEnvironmentBlock([]string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
