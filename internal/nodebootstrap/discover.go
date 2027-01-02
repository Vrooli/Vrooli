package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// discoveryTimeout bounds the look for Bridge on the local network.
const discoveryTimeout = 10 * time.Second

// discoverControlPlane asks the installed node agent, which already knows how
// Bridge announces itself on the local network, and returns the address and name
// it found. Empty means none was found.
func discoverControlPlane(ctx context.Context, rt Runtime) (string, string) {
	agent := strings.TrimSpace(rt.getenv("BRIDGE_AGENT_BIN"))
	if agent == "" {
		_, _, name := publicbundle.Paths(publicbundle.Target{OS: rt.GOOS, Arch: rt.GOARCH}, false)
		for _, dir := range []string{publicbundle.RuntimeBinDir(rt.Home), filepath.Dir(rt.ExePath)} {
			if candidate := filepath.Join(dir, name); dir != "" && dir != "." && isExecutable(candidate, rt.GOOS) {
				agent = candidate
				break
			}
		}
	}
	if agent == "" {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	result, err := rt.Exec.Run(ctx, ExecSpec{Name: agent, Args: []string{"--find-control-plane"}})
	found, name, _ := strings.Cut(strings.TrimSpace(result.Stdout), "\t")
	if err != nil || result.ExitCode != 0 || found == "" {
		return "", ""
	}
	return found, strings.TrimSpace(name)
}

// allowedAfterJoining is the most that Bridge may do here once this join is
// through. A limit that is there already stays, unless this join names another.
func allowedAfterJoining(opts Options) string {
	level := opts.Limit
	if level == "" {
		level, _ = nodestate.AllowedLevel(opts.StateDir)
	}
	return LevelInWords(level)
}

// LevelInWords says what a level gives the first computer.
func LevelInWords(level string) string {
	switch level {
	case nodestate.LevelFull:
		return "It has full control of this computer."
	case nodestate.LevelOperate:
		return "It sees how this computer is doing and runs jobs here. It may not take it over."
	}
	return "It sees that this computer is on and how busy it is. It may not run jobs or change it."
}

// confirmFound asks before joining a Bridge that was found rather than named.
// Anything on the network can announce itself as one, so only a person may say
// it is theirs: without a terminal the join stops and shows how to name it.
func confirmFound(rt Runtime, url, name, allowed string, args []string) error {
	which := "the Bridge"
	if name != "" {
		which = fmt.Sprintf("%q", name)
	}
	_, _ = fmt.Fprintf(rt.Stderr, "Found %s on this network at %s.\n%s\n", which, url, allowed)
	if !rt.Interactive {
		command := []string{"vrooli node join --control-plane-url", shellQuote(url)}
		for _, arg := range args {
			command = append(command, shellQuote(arg))
		}
		return fmt.Errorf("not joined: nobody is here to confirm it. If that is your Bridge, run\n  %s", strings.Join(command, " "))
	}
	_, _ = fmt.Fprintf(rt.Stderr, "Join %s at %s? [y/N] ", which, url)
	switch strings.ToLower(strings.TrimSpace(readLine(rt.Stdin))) {
	case "y", "yes":
		return nil
	}
	return errors.New("not joined")
}

// readLine reads one line and nothing past it, which later prompts may need.
func readLine(r io.Reader) string {
	var line []byte
	one := make([]byte, 1)
	for r != nil {
		n, err := r.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			line = append(line, one[0])
		}
		if err != nil {
			break
		}
	}
	return string(line)
}

// shellQuote writes one argument so that pasting it passes it on unchanged.
func shellQuote(value string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=,", r)
	}
	if value != "" && strings.IndexFunc(value, func(r rune) bool { return !plain(r) }) < 0 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
