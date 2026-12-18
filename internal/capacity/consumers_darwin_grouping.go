package capacity

import (
	"path"
	"strings"
)

// darwinProcessUsage is one macOS process sample before it is grouped into a
// host unit. macOS has no cgroups, so Vega groups processes by executable
// basename; the synthetic path keeps the Linux scope vocabulary (a stable unit
// holding processes) while making the platform difference explicit.
type darwinProcessUsage struct {
	PID           int
	Name          string
	Tasks         int64
	ResidentBytes int64
	CPUMicros     int64
	Readable      bool
}

func darwinScopeName(comm string) string {
	name := strings.TrimSpace(path.Base(strings.TrimSpace(comm)))
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\x00", "")
	if name == "" || name == "." || name == "/" {
		return ""
	}
	return name
}

func darwinScopePath(comm string) string {
	name := darwinScopeName(comm)
	if name == "" {
		return ""
	}
	return "/darwin/" + name
}

func aggregateDarwinProcesses(usage []darwinProcessUsage) []ScopeUse {
	byName := map[string]*ScopeUse{}
	for _, item := range usage {
		name := darwinScopeName(item.Name)
		if name == "" {
			continue
		}
		scopePath := "/darwin/" + name
		entry := byName[scopePath]
		if entry == nil {
			entry = &ScopeUse{Path: scopePath, Tasks: 0, ChargedBytes: 0, CacheBytes: 0, SwapBytes: -1, CPUMicros: 0}
			byName[scopePath] = entry
		}
		if item.Tasks > 0 {
			entry.Tasks += item.Tasks
		} else if entry.Tasks >= 0 {
			entry.Tasks = -1
		}
		if item.ResidentBytes >= 0 {
			entry.ChargedBytes += item.ResidentBytes
		} else {
			entry.ChargedBytes = -1
		}
		if item.CPUMicros >= 0 {
			entry.CPUMicros += item.CPUMicros
		} else {
			entry.CPUMicros = -1
		}
	}
	out := make([]ScopeUse, 0, len(byName))
	for _, entry := range byName {
		out = append(out, *entry)
	}
	return out
}
