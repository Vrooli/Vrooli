//go:build linux

package resources

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestManagedConsoleSubmitsOneLine(t *testing.T) {
	dir := t.TempDir()
	reader, err := prepareManagedConsole(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := writeManagedConsole(dir, "list\n"); err != nil {
		t.Fatal(err)
	}
	got, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil || got != "list\n" {
		t.Fatalf("read console = %q, %v", got, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedConsole(dir, "list\n"); !errors.Is(err, unix.ENXIO) {
		t.Fatalf("without a reader, got %v, want ENXIO", err)
	}
}

func TestManagedConsoleRejectsNonFIFO(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, managedConsoleFIFO)
	if err := os.WriteFile(path, []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}
	if console, err := prepareManagedConsole(dir); err == nil {
		console.Close()
		t.Fatal("a preexisting regular file must not become console input")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "retained" {
		t.Fatalf("unexpected file modification: %q, %v", data, err)
	}
}
