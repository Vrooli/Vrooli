// Package buildidentity contains the lifecycle-injected source identity
// embedded into the Web Console API binary at build time.
package buildidentity

// SourceIdentity is set by Go's -ldflags -X from the lifecycle's selected
// scenario source fingerprint. An empty value means this binary was not built
// through the identity-aware lifecycle path.
var SourceIdentity string
