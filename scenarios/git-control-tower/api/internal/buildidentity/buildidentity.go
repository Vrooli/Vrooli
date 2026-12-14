// Package buildidentity contains the authored source identity embedded into
// the Git Control Tower API binary at build time.
package buildidentity

// SourceIdentity is set by Go's -ldflags -X from the lifecycle's selected
// scenario source fingerprint. An empty value means this API binary was not
// built through the identity-aware lifecycle path.
var SourceIdentity string
