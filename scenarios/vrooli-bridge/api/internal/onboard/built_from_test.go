package onboard

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// The staged program is asked about the files that arrived, and only those: a
// node that already held generated or local work of its own must not be judged
// on it. The list rides stdin, NUL-separated, exactly as the file check sends
// the files it asks about.
func TestBuiltFromAsksAboutExactlyTheFilesThatArrived(t *testing.T) {
	home := t.TempDir()
	staged := filepath.Join(home, "staged", "vrooli")
	writeShipFile(t, staged, "#!/bin/sh\ncat > \"$HOME/saw.txt\"\nprintf '%s\\n' \"$*\" > \"$HOME/argv.txt\"\nprintf 'verified\\n'\nexit 0\n", 0o755)

	d := &sshDriver{stream: localShellStream(home), shipRecords: memShipRecords{}}
	files := []string{"cmd/vrooli/main.go", "go.mod", "packages/proto/gen/.vrooli-proto-artifact.json"}
	together, err := d.BuiltFrom(context.Background(),
		Conn{Host: "node", Port: 22, User: "owner"}, NodePlatform{OS: "linux", Arch: "amd64"},
		staged, filepath.Join(home, "vrooli"), files)
	if err != nil {
		t.Fatalf("BuiltFrom: %v", err)
	}
	if !together {
		t.Fatalf("BuiltFrom said the files are of another version")
	}
	if argv := strings.TrimSpace(readFile(t, filepath.Join(home, "argv.txt"))); argv != "version --check-source "+sourceFilesFlag {
		t.Fatalf("the staged program was run as %q", argv)
	}
	if saw := readFile(t, filepath.Join(home, "saw.txt")); saw != nulListString(files) {
		t.Fatalf("the staged program read %q, want the delivered list", saw)
	}
}

// The node's answer is read as it always was: 0 is "yes", the other-source code
// is "no", and anything else is a failure to check at all.
func TestBuiltFromReadsTheNodesAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		script   string
		together bool
		wantErr  bool
	}{
		"built from these files": {script: "exit 0", together: true},
		"built from other files": {script: "exit 3"},
		"cannot check at all":    {script: "echo boom >&2; exit 7", wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			staged := filepath.Join(home, "vrooli")
			writeShipFile(t, staged, "#!/bin/sh\ncat > /dev/null\n"+tc.script+"\n", 0o755)
			d := &sshDriver{stream: localShellStream(home), shipRecords: memShipRecords{}}
			together, err := d.BuiltFrom(context.Background(),
				Conn{Host: "node", Port: 22, User: "owner"}, NodePlatform{OS: "linux", Arch: "amd64"},
				staged, filepath.Join(home, "tree"), []string{"go.mod"})
			if tc.wantErr {
				if err == nil {
					t.Fatal("a program that could not check its files was accepted")
				}
				return
			}
			if err != nil || together != tc.together {
				t.Fatalf("BuiltFrom = %t, %v; want %t", together, err, tc.together)
			}
		})
	}
}

// The Windows form carries the same flag; the list still rides stdin.
func TestBuiltFromCommandCarriesTheDeliveredListFlag(t *testing.T) {
	for _, targetOS := range []string{"linux", "darwin", "windows"} {
		if command := builtFromCommand(targetOS, "/staged/vrooli", "/tree"); !strings.Contains(command, "version --check-source "+sourceFilesFlag) {
			t.Fatalf("%s command does not ask about the delivered files: %s", targetOS, command)
		}
	}
}

func nulListString(files []string) string { return string(nulList(files)) }
