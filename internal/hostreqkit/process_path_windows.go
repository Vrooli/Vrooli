//go:build windows

package hostreqkit

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func persistedWindowsPath() string {
	var values []string
	for _, location := range []struct {
		root registry.Key
		dir  string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
		{registry.CURRENT_USER, `Environment`},
	} {
		key, err := registry.OpenKey(location.root, location.dir, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, _, valueErr := key.GetStringValue("Path")
		_ = key.Close()
		if valueErr != nil || strings.TrimSpace(value) == "" {
			continue
		}
		values = append(values, value)
	}
	return strings.Join(values, ";")
}

func refreshProcessPath() string {
	current := os.Getenv("PATH")
	merged := MergeWindowsPath(current, persistedWindowsPath(), os.LookupEnv)
	if merged != current {
		_ = os.Setenv("PATH", merged)
	}
	return merged
}
