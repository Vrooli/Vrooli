// Package accounttool plans and applies exact, checksum-pinned, per-user
// installs of full-profile Vrooli host tools without system privileges.
//
// Supported tools come only from the embedded full-profile URL manifests. The
// package owns one private state subtree under the user's existing Vrooli
// runtime home, stages acquisitions there, verifies bytes and bounds before a
// non-clobbering commit, and records only the exact paths it created.
package accounttool
