package versionledger

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

// A draft begun from a release is that release's files under a new version, with
// the version stamped into them (header, stylesheet key, usage-contract identity)
// and a formatter pass over the source it touched. Whether a draft carries work
// is therefore the question of whether it differs from its release by anything
// beyond those: the version string and whitespace. That is the only rule for
// "safe to discard without --force".
//
// Files that tooling re-derives in place (the dependency lock, the preview
// capture) are not authored work. A file the release has and the draft lacks is
// not counted either: draft-begin drops files outside the version shape, so the
// absence cannot be told from a deletion.

var whitespace = regexp.MustCompile(`\s+`)

func isDerivedDraftFile(name string) bool {
	return name == "dependencies.json" || name == "preview.png"
}

// draftContentChanges lists the files of the draft directory that differ from
// the release directory beyond the version stamp, as relative paths. Both
// directory arguments are relative to the library root. releaseVersion may be
// empty (an asset with no release): every authored file then counts.
func draftContentChanges(root *os.Root, draftDir, releaseDir, draftVersion, releaseVersion string) ([]string, error) {
	files := root.FS()
	var changed []string
	err := fs.WalkDir(files, draftDir, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		relative := strings.TrimPrefix(name, draftDir+"/")
		if isDerivedDraftFile(path.Base(relative)) {
			return nil
		}
		draft, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if releaseVersion == "" {
			changed = append(changed, relative)
			return nil
		}
		release, err := fs.ReadFile(files, path.Join(releaseDir, relative))
		if err != nil {
			if os.IsNotExist(err) || strings.Contains(err.Error(), "no such file") {
				changed = append(changed, relative) // added in the draft
				return nil
			}
			return err
		}
		if normalizeDraftFile(draft, draftVersion, releaseVersion) != normalizeDraftFile(release, draftVersion, releaseVersion) {
			changed = append(changed, relative)
		}
		return nil
	})
	sort.Strings(changed)
	return changed, err
}

// normalizeDraftFile reduces a file to what is not stamping: both version
// strings become one placeholder and whitespace is dropped.
func normalizeDraftFile(content []byte, versions ...string) string {
	text := string(content)
	for _, version := range versions {
		if version != "" {
			text = strings.ReplaceAll(text, version, "\x00")
		}
	}
	return whitespace.ReplaceAllString(text, "")
}

func describeChanges(changed []string) string {
	const shown = 5
	if len(changed) <= shown {
		return strings.Join(changed, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(changed[:shown], ", "), len(changed)-shown)
}

// draftTestsDir is where the draft's own tests live, relative to the library
// root: library/tests/<kind>/<asset>/<draft>/, beside the version folders'
// <kind>/<asset>/versions/<draft>/. Publishing moves it to the release; a
// discard removes it, since the source it imports goes with the draft.
func draftTestsDir(draftDir, version string) string {
	assetDir := path.Dir(path.Dir(draftDir))
	return path.Join("tests", path.Dir(assetDir), path.Base(assetDir), version)
}

// draftTestChanges lists the draft's own test files as changes: tests are work
// the release does not have, so a draft that has any is never "nothing to lose".
func draftTestChanges(root *os.Root, testsDir string) ([]string, error) {
	var changed []string
	err := fs.WalkDir(root.FS(), testsDir, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if !entry.IsDir() {
			changed = append(changed, strings.TrimPrefix(name, "tests/"))
		}
		return nil
	})
	return changed, err
}
