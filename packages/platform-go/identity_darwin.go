//go:build darwin

package platform

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func runAsInvokingUserInSession(ctx context.Context, name string, args []string, options IdentityCommandOptions) error {
	return runIdentityCommand(ctx, name, args, nil, options)
}

func runAsInvokingUserInSessionWithInput(ctx context.Context, name string, args []string, input []byte, options IdentityCommandOptions) error {
	return runIdentityCommand(ctx, name, args, input, options)
}

func runIdentityCommand(ctx context.Context, name string, args []string, input []byte, options IdentityCommandOptions) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("platform: identity command is empty")
	}
	uid := strconv.Itoa(os.Getuid())
	invoked := append([]string(nil), args...)
	if len(options.Env) > 0 {
		invoked = append(append([]string{"/usr/bin/env"}, options.Env...), name)
		invoked = append(invoked, args...)
	} else {
		invoked = append([]string{name}, args...)
	}
	command := "launchctl"
	argv := append([]string{"asuser", uid}, invoked...)
	if os.Geteuid() == 0 {
		operatorUID := strings.TrimSpace(os.Getenv("SUDO_UID"))
		if operatorUID == "" {
			// A real root login is already the invoking identity. There is no
			// lower-privileged launchd session to enter.
			command = invoked[0]
			argv = invoked[1:]
			goto execute
		}
		if _, err := strconv.Atoi(operatorUID); err != nil {
			return fmt.Errorf("platform: resolve invoking-user uid: %w", err)
		}
		uid = operatorUID
		argv = append([]string{"-u", strings.TrimSpace(os.Getenv("SUDO_USER")), "-H", "--", "launchctl", "asuser", uid}, invoked...)
		command = "sudo"
	}

execute:
	return executeIdentityCommand(ctx, command, argv, input, options)
}
