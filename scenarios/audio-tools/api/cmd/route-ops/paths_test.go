package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestArtifactCandidatesStayWhereStagedArtifactsAre(t *testing.T) {
	home := t.TempDir()
	want := []string{
		filepath.Join(home, ".local", "share", "vrooli", "resources", "piper", "voices/a.onnx"),
		filepath.Join(home, ".vrooli", "data", "resources", "piper", "voices/a.onnx"),
		filepath.Join(home, ".vrooli", "data", "vrooli", "piper", "voices/a.onnx"),
	}
	if got := artifactCandidates(home, "piper", "voices/a.onnx"); !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}
