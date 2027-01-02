package proposals

import (
	"fmt"
	"strings"

	"swarm-manager/internal/backlog"
)

func splitRef(ref string) (backlog.BacklogKind, string, error) {
	parts := strings.SplitN(ref, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid ref %q", ref)
	}
	kind, err := backlog.ParseBacklogKind(parts[0])
	if err != nil {
		return "", "", err
	}
	return kind, parts[1], nil
}
