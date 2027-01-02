package agentharness

import (
	"testing"
	"time"
)

// WS-32 increment 2: reaching this machine's own remote hosts is an ordinary
// local action for a trusted agent, so a combined `ssh … && scp …` is admitted.
// Only a command that itself publishes outside Vrooli (an ssh that runs
// `git push`) trips the outside-message guard.
func TestLocalRemoteShellAndCopyAreNotHardStops(t *testing.T) {
	for _, tc := range []struct {
		name    string
		command string
		want    HardStopClass
	}{
		{name: "remote shell", command: `ssh deploy@vps "uname -a"`},
		{name: "remote copy", command: `scp -r build/ deploy@vps:/srv/app/`},
		{name: "combined remote shell and copy", command: `ssh deploy@vps "mkdir -p /srv/app" && scp -r build/ deploy@vps:/srv/app/`},
		{name: "remote read", command: `ssh deploy@vps "cat /etc/os-release" ; scp deploy@vps:/tmp/log /tmp/log`},
		{name: "publishing through a remote shell", command: `ssh deploy@vps "cd /srv/app && git push"`, want: HardStopOutsideMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := ToolEvent{Runner: "opencode", Tool: "bash", Arguments: []string{tc.command}}
			if err := event.Normalize(time.Now()); err != nil {
				t.Fatal(err)
			}
			if got := hardStopForEvent(event); got != tc.want {
				t.Fatalf("hard stop = %q, want %q for %q", got, tc.want, tc.command)
			}
		})
	}
}
