//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/api-core/storage"
)

func findLiveOwner() (liveOwner, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return liveOwner{}, fmt.Errorf("read process table: %w", err)
	}
	owners := []liveOwner{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		proc := filepath.Join("/proc", entry.Name())
		exe, err := os.Readlink(filepath.Join(proc, "exe"))
		if err != nil || !strings.HasPrefix(filepath.Base(exe), "program-runtime-api-live") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(proc, "environ"))
		if err != nil {
			continue
		}
		env := map[string]string{}
		for _, item := range strings.Split(string(raw), "\x00") {
			key, value, ok := strings.Cut(item, "=")
			if ok {
				switch key {
				case "SCENARIO_NAME", "SCENARIO_DATA_DIR", "VROOLI_SCENARIO", "VROOLI_STORAGE_NAMESPACE", "VROOLI_VARIANT":
					env[key] = value
				}
			}
		}
		if env["SCENARIO_NAME"] != "program-runtime" || env["VROOLI_SCENARIO"] != "program-runtime" || env["VROOLI_STORAGE_NAMESPACE"] != "program-runtime" || env["VROOLI_VARIANT"] != "live" || env["SCENARIO_DATA_DIR"] == "" {
			continue
		}
		path := filepath.Join(env["SCENARIO_DATA_DIR"], "program-runtime.db")
		resolved, err := storage.SQLitePath(storage.SQLiteConfig{Scenario: "program-runtime", EnvGet: func(key string) string { return env[key] }})
		if err != nil || filepath.Clean(resolved) != filepath.Clean(path) {
			continue
		}
		sameOpenFile := false
		fds, err := os.ReadDir(filepath.Join(proc, "fd"))
		if err == nil {
			for _, fd := range fds {
				target, err := os.Readlink(filepath.Join(proc, "fd", fd.Name()))
				if err != nil || filepath.Clean(target) != filepath.Clean(path) {
					continue
				}
				sameOpenFile = true
				break
			}
		}
		if sameOpenFile {
			owners = append(owners, liveOwner{PID: pid, DBPath: path, Env: env, FDTarget: path})
		}
	}
	if len(owners) != 1 {
		return liveOwner{}, fmt.Errorf("expected one live owner process with its resolved database open; found %d", len(owners))
	}
	return owners[0], nil
}
