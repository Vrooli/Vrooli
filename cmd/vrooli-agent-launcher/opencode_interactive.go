package main

import (
	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
)

// adaptOpenCodeInteractive translates the OpenCode 1 interactive contract to
// OpenCode 2 through the shared owner package.
func adaptOpenCodeInteractive(agent, path, dir string, args, environment []string) (outArgs, outEnvironment []string) {
	return opencodeversion.AdaptInteractive(agent, path, dir, args, environment)
}
