package nodebootstrap

import "github.com/vrooli/vrooli/internal/hostreqspec"

// Go runtime OS tokens used for cross-target bootstrap decisions. The typed
// vocabulary lives in hostreqspec so platform checks cannot drift to ad-hoc
// strings.
const (
	platformLinux   = string(hostreqspec.PlatformLinux)
	platformDarwin  = string(hostreqspec.PlatformDarwin)
	platformWindows = string(hostreqspec.PlatformWindows)
)
