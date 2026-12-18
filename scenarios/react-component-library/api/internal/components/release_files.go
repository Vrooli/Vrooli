package components

import "path/filepath"

// toolingOwnedReleaseFiles are the two files of a published release that the
// catalog build re-derives in place: the dependency lock (generate-locks.mjs
// rewrites it when a major-line dependency resolves differently) and the
// captured preview image. Everything else a release ships is immutable.
var toolingOwnedReleaseFiles = map[string]bool{
	"dependencies.json": true,
	"preview.png":       true,
}

// IsAuthoredReleaseFile identifies bytes frozen by the release immutability
// contract: every file of a release except the tooling-owned set. Sources,
// stylesheets, strings, and the story, usage and experience contracts are all
// release bytes; generate-story-contracts.mjs writes story.json only when it is
// missing, so after creation it is authored. It is the same predicate as
// `isTrackedReleaseFile` in tooling/generate-release-hashes.mjs, and both are
// tested against library/release-file-cases.json.
//
// A caller that means "source modules" (analysis of TypeScript, not the
// immutability oracle) must not use this; there is none today, because every
// caller verifies or records ledger entries.
func IsAuthoredReleaseFile(path string) bool {
	return !toolingOwnedReleaseFiles[filepath.Base(filepath.ToSlash(path))]
}
