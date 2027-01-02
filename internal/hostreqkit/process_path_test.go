package hostreqkit

import (
	"strings"
	"testing"
)

func windowsEnvLookup(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		for key, value := range values {
			if strings.EqualFold(key, name) {
				return value, true
			}
		}
		return "", false
	}
}

func TestMergeWindowsPathAddsPersistedEntriesWithoutDemotingCurrent(t *testing.T) {
	lookup := windowsEnvLookup(map[string]string{
		"ProgramFiles": `C:\Program Files`,
		"USERPROFILE":  `C:\Users\alice`,
	})
	current := `C:\Users\alice\.vrooli\bin` + `;` + `C:\Windows\System32` + `;` + `C:\Windows`
	persisted := `C:\Windows\System32;%ProgramFiles%\Git\cmd;"%USERPROFILE%\.vrooli\bin";C:\Tools\jq\"`
	got := MergeWindowsPath(current, persisted, lookup)
	want := `C:\Users\alice\.vrooli\bin;C:\Windows\System32;C:\Windows;C:\Program Files\Git\cmd;C:\Tools\jq`
	if got != want {
		t.Fatalf("MergeWindowsPath() = %q, want %q", got, want)
	}
}

func TestMergeWindowsPathDeduplicatesCaseAndSeparatorVariants(t *testing.T) {
	lookup := windowsEnvLookup(map[string]string{"ProgramFiles": `C:\Program Files`})
	got := MergeWindowsPath(
		`C:\Program Files\Git\cmd;C:\Windows`,
		`c:\program files\git\cmd\;%ProgramFiles%\Git\cmd;C:\Tools`,
		lookup,
	)
	want := `C:\Program Files\Git\cmd;C:\Windows;C:\Tools`
	if got != want {
		t.Fatalf("MergeWindowsPath() = %q, want %q", got, want)
	}
}

func TestMergeWindowsPathLeavesCurrentUnchangedWhenNothingPersisted(t *testing.T) {
	current := `C:\Windows;C:\Tools`
	if got := MergeWindowsPath(current, "", nil); got != current {
		t.Fatalf("MergeWindowsPath() = %q, want %q", got, current)
	}
}
