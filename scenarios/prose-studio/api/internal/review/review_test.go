package review

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewWorkerRunsTheHelperWithItsArguments(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0o755))
	script := filepath.Join(root, "scripts", "review_ledger.py")
	require.NoError(t, os.WriteFile(script, []byte(
		"import json, sys\nprint(json.dumps({'args': sys.argv[1:]}))\n"), 0o644))

	data, err := NewWorker(root)(context.Background(), nil, "--owner", "/owner", "list", "--json")
	require.NoError(t, err)
	var payload struct{ Args []string }
	require.NoError(t, json.Unmarshal(data, &payload))
	require.Equal(t, []string{"--owner", "/owner", "list", "--json"}, payload.Args)
}

func TestNewWorkerUsesValidatedConfiguredPython(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "scripts", "review_ledger.py"), []byte("print('{}')\n"), 0o644))
	interpreter := filepath.Join(t.TempDir(), "python")
	require.NoError(t, os.WriteFile(interpreter, []byte("#!/bin/sh\nprintf '%s' '{\"ok\":true}'\n"), 0o755))
	t.Setenv("PROSE_STUDIO_PYTHON", interpreter)
	data, err := NewWorker(root)(context.Background(), nil, "list")
	require.NoError(t, err)
	require.JSONEq(t, `{"ok":true}`, string(data))
}

func TestNewWorkerRejectsUnavailableConfiguredPython(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "scripts", "review_ledger.py"), []byte("print('{}')\n"), 0o644))
	t.Setenv("PROSE_STUDIO_PYTHON", filepath.Join(t.TempDir(), "missing-python"))
	_, err := NewWorker(root)(context.Background(), nil, "list")
	require.ErrorContains(t, err, "Python executable")
}

func TestNewWorkerRejectsNulArgument(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scripts"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "scripts", "review_ledger.py"), []byte("print('{}')\n"), 0o644))
	_, err := NewWorker(root)(context.Background(), nil, "bad\x00arg")
	require.ErrorContains(t, err, "argument is invalid")
}

func TestNewWorkerRefusesWhenTheHelperIsAbsent(t *testing.T) {
	_, err := NewWorker(t.TempDir())(context.Background(), nil, "list")
	require.ErrorContains(t, err, "not installed")
}
