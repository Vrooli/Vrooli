// Package brandsurface defines public asset locations used by discovery and delivery.
package brandsurface

import "strings"

// The fleet "/public/*" convention: anything served under the URL path prefix
// /public/ is publicly fetchable by anonymous clients (iOS Add-to-Home-Screen,
// link unfurlers, Open Graph crawlers). The contract is the URL prefix, NOT any
// framework's source-dir name. For a Vite scenario the publicDir (ui/public)
// serves at URL "/", so nesting a "public" directory inside it
// (ui/public/public) serves those files under "/public/". An edge Cloudflare
// Access bypass scoped to <host>/public can then serve a scenario's branding/
// PWA/OG assets to anonymous fetchers without weakening Access on the rest of
// the app. Both the convention rule and its fixer read these definitions, so
// "what is a public asset" and "where it belongs" have exactly one source.
const (
	// PublicURLPrefix is the canonical public URL path prefix (with trailing
	// slash) under which assets are publicly fetchable by convention.
	PublicURLPrefix = "/public/"
	// RootAssetSourceDir is the Vite publicDir whose files serve at URL root "/".
	RootAssetSourceDir = "ui/public"
	// PublicAssetSourceDir is the directory inside the publicDir whose files
	// serve under PublicURLPrefix (the intentional ui/public/public nesting).
	PublicAssetSourceDir = RootAssetSourceDir + "/public"
	// PublicRefPrefix is the document-relative form of PublicURLPrefix used by
	// head links. Served from the host root (the scenario server injects
	// <base href="/">) it resolves under PublicURLPrefix, which the Access
	// bypass covers; behind a path-prefix proxy it resolves under that prefix
	// instead of escaping to the proxy host's root.
	PublicRefPrefix = "public/"
	// ManifestAppRoot is start_url and scope for a manifest served under
	// PublicURLPrefix: the app root, relative to the manifest, so the
	// installed app launches into the app (not the asset folder) and the
	// manifest stays correct behind a path-prefix proxy.
	ManifestAppRoot = "../"
)

// PublicAssetPath is the path of a public branding asset beneath the public
// surface, whichever form its reference takes: "/x", "x", "./x", "/public/x",
// "public/x" or "./public/x" all name "x".
func PublicAssetPath(ref string) string {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "./")
	ref = strings.TrimPrefix(ref, "/")
	return strings.TrimPrefix(ref, PublicRefPrefix)
}

// PublicHeadRef is the canonical head-link reference for a public branding
// asset: document-relative under the public surface ("public/favicon.svg").
// docs/concepts/PUBLIC_ASSETS.md §"Adopter requirements".
func PublicHeadRef(ref string) string {
	return PublicRefPrefix + PublicAssetPath(ref)
}

// PublicSocialImageURL is the canonical og:image / twitter:image value: the
// absolute /public/ path, because Open Graph expects an absolute image URL and
// a host-agnostic build can only fix the path.
func PublicSocialImageURL(ref string) string {
	return PublicURLPrefix + PublicAssetPath(ref)
}

// RequiredManifestKeys are the manifest fields a complete, installable manifest
// must declare. theme_color/background_color come from the visual system, not
// identity, so they are required-present here but their value is owned by the
// theme-color rules.
var RequiredManifestKeys = []string{
	"name", "short_name", "description",
	"theme_color", "background_color",
	"display", "start_url", "icons",
}
