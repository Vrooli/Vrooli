package nodestate

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func systemMachineID() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if name, value, ok := strings.Cut(line, "="); ok && strings.Contains(name, `"IOPlatformUUID"`) {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}
