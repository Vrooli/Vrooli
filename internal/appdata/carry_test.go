package appdata

import (
	"os"
	"path/filepath"
	"testing"
)

// The two releases can hold the same number of bytes and differ in names,
// contents, or just an empty folder. None of those differences is disposable.
func TestCarryKeepsTheEarlierDirectoryStructure(t *testing.T) {
	c := newComputer(t)
	before := c.updated()
	for _, dir := range []string{before, c.data("")} {
		c.write(filepath.Join(dir, "folders", "same"), "record")
		c.must(os.MkdirAll(filepath.Join(dir, "unchanged", "新"), 0o700))
	}
	c.must(os.MkdirAll(filepath.Join(before, "folders", "cafe 一"), 0o700))
	c.must(os.MkdirAll(c.data("folders/cafe 二"), 0o700))
	c.must(os.MkdirAll(filepath.Join(before, "new", "empty"), 0o700))
	c.must(os.MkdirAll(c.data("new"), 0o700))
	c.write(filepath.Join(before, "swapped", "X"), "A")
	c.write(filepath.Join(before, "swapped", "Y"), "B")
	c.write(c.data("swapped/X"), "B")
	c.write(c.data("swapped/Y"), "A")
	c.must(c.start())
	for name, want := range map[string]string{
		"folders": "cafe 一", "folders.older": "cafe 二", "new": "empty",
	} {
		entries, err := os.ReadDir(c.data(name))
		c.must(err)
		if len(entries) == 0 || entries[0].Name() != want || !entries[0].IsDir() {
			t.Fatalf("%s contains %v, expected folder %q", name, entries, want)
		}
	}
	c.want(c.data("swapped/X"), "A")
	c.want(c.data("swapped.older/X"), "B")
	c.gone(c.data("unchanged.older"))
	c.must(c.store().carry(t.Context(), before))
	c.gone(c.data("folders.older-2"))
	c.gone(c.data("swapped.older-2"))
}
