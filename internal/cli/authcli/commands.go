package authcli

import (
	"github.com/vrooli/vrooli/internal/cli/commandtree"
)

type CommandID string

const (
	CommandStatus    CommandID = "status"
	CommandFailModes CommandID = "fail-modes"
)

func CommandSpecs() []commandtree.Spec[CommandID] {
	return []commandtree.Spec[CommandID]{
		{
			Name:    string(CommandStatus),
			Summary: "Report sign-in state for host tools (buf, future: claude, codex, gh, ...)",
			Group:   "Authentication",
			Help: commandtree.Help{
				Description: "Reads each tool's local credential store to report whether the operator is signed in. The default probe is offline; pass --check-expiry to additionally validate tokens against the upstream service.",
			},
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{
					{
						Name:        "--check-expiry",
						Description: "Validate tokens against the upstream service (generates network traffic; default off)",
					},
					commandtree.JSONOption(),
				},
			},
			Handler: CommandStatus,
		},
		{
			Name:    string(CommandFailModes),
			Summary: "Report, per operation class, what happens when an authorization dependency is unavailable",
			Group:   "Authentication",
			Help: commandtree.Help{
				Description: "Reads the one declared fail-mode posture from the shared authorization layer (packages/api-core/authn). It answers one question for every operation class: when the identity or decision dependency is unavailable, does the request stay public, get labelled and continue, cannot-be-decided (fail closed), or require the operator?",
			},
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{commandtree.JSONOption()},
			},
			Handler: CommandFailModes,
		},
	}
}
