package forge

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

// declaredStorageEntries mirrors resource.json's storage.entries. The audit is
// deliberately explicit: it must flag a top-level directory that the resource
// contract does not own, not silently accept it.
var declaredStorageEntries = []storageEntry{
	{Name: "ledger", Subpath: "ledger", Class: "state", Regenerable: false},
	{Name: "artifacts", Subpath: "artifacts", Class: "data", Regenerable: false},
	{Name: "catalog", Subpath: "catalog", Class: "state", Regenerable: false},
	{Name: "datasets", Subpath: "datasets", Class: "data", Regenerable: false},
	{Name: "adapters", Subpath: "adapters", Class: "data", Regenerable: false},
	{Name: "experiments", Subpath: "experiments", Class: "state", Regenerable: false},
	{Name: "leases", Subpath: "leases", Class: "state", Regenerable: false},
	{Name: "workers", Subpath: "workers", Class: "state", Regenerable: false},
	{Name: "assignments", Subpath: "assignments", Class: "state", Regenerable: false},
	{Name: "transfer", Subpath: "transfer", Class: "data", Regenerable: false},
	{Name: "work", Subpath: "work", Class: "state", Regenerable: true},
	{Name: "models", Subpath: "models", Class: "data", Regenerable: false},
	{Name: "toolchain", Subpath: "toolchain", Class: "cache", Regenerable: true},
	{Name: "qualification", Subpath: "qualification", Class: "data", Regenerable: false},
}

type storageEntry struct {
	Name        string `json:"name"`
	Subpath     string `json:"subpath"`
	Class       string `json:"class"`
	Regenerable bool   `json:"regenerable"`
}

type storageEntryReport struct {
	Name        string `json:"name"`
	Subpath     string `json:"subpath"`
	Class       string `json:"class"`
	Regenerable bool   `json:"regenerable"`
	Exists      bool   `json:"exists"`
	Bytes       int64  `json:"bytes"`
	Files       int64  `json:"files"`
}

type storageAuditReport struct {
	Schema     string               `json:"schema"`
	Root       string               `json:"root"`
	Entries    []storageEntryReport `json:"entries"`
	Undeclared []storageEntryReport `json:"undeclared"`
	TotalBytes int64                `json:"total_bytes"`
}

const storageAuditSchema = "model-forge.storage-audit/v1"

func storageCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "storage", Description: "Audit declared storage and prune regenerable intermediates", Subcommands: []cliapp.Command{
		{Name: "audit", Description: "Report every declared entry, its size, and any undeclared top-level path", Usage: "resource-model-forge storage audit [--root PATH] [--json]", Run: func(args []string) error { return runStorageAudit(deps, args) }},
		{Name: "prune", Description: "Delete known regenerable intermediates under artifacts/ and work/ with a receipt", Usage: "resource-model-forge storage prune [--confirm] [--root PATH] [--json]", Run: func(args []string) error { return runStoragePrune(deps, args) }},
	}}
}

func runStorageAudit(deps Deps, args []string) error {
	fs := flag.NewFlagSet("storage audit", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("storage audit accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	report, err := auditStorage(root)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, report)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "Model Forge storage\nroot: %s\ntotal: %s\n\n%-16s %-10s %-10s %-8s %s\n", report.Root, formatBytes(report.TotalBytes), "ENTRY", "CLASS", "SIZE", "FILES", "REGENERABLE"); err != nil {
		return err
	}
	for _, entry := range report.Entries {
		regenerable := "no"
		if entry.Regenerable {
			regenerable = "yes"
		}
		size := formatBytes(entry.Bytes)
		if !entry.Exists {
			size = "-"
		}
		if _, err := fmt.Fprintf(deps.Stdout, "%-16s %-10s %-10s %-8d %s\n", entry.Name, entry.Class, size, entry.Files, regenerable); err != nil {
			return err
		}
	}
	if len(report.Undeclared) > 0 {
		if _, err := fmt.Fprintln(deps.Stdout, "\nUNDECLARED TOP-LEVEL PATHS"); err != nil {
			return err
		}
		for _, entry := range report.Undeclared {
			if _, err := fmt.Fprintf(deps.Stdout, "  %-28s %s\n", entry.Name, formatBytes(entry.Bytes)); err != nil {
				return err
			}
		}
	}
	return nil
}

func runStoragePrune(deps Deps, args []string) error {
	fs := flag.NewFlagSet("storage prune", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	confirm := fs.Bool("confirm", false, "Actually delete; without it, report only")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("storage prune accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	candidates, err := findIntermediateCandidates(root)
	if err != nil {
		return err
	}
	var candidateBytes, removedBytes int64
	sizes := make(map[string]int64, len(candidates))
	removed := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		bytes, err := pathSize(candidate)
		if err != nil {
			return fmt.Errorf("measure %s: %w", candidate, err)
		}
		sizes[candidate] = bytes
		candidateBytes += bytes
	}
	if *confirm {
		for _, candidate := range candidates {
			if err := os.RemoveAll(candidate); err != nil {
				return fmt.Errorf("remove %s: %w", candidate, err)
			}
			removed = append(removed, candidate)
			removedBytes += sizes[candidate]
		}
	}
	receipt := map[string]any{
		"schema": "model-forge.storage-prune-receipt/v1", "root": root,
		"confirmed": *confirm, "candidates": candidates, "removed": removed,
		"candidate_bytes": candidateBytes, "removed_bytes": removedBytes, "created_at": deps.Now().UTC(),
	}
	if *confirm {
		artifactDir := filepath.Join(root, "artifacts")
		if err := os.MkdirAll(artifactDir, 0o700); err != nil {
			return err
		}
		receiptPath := filepath.Join(artifactDir, "storage-prune-receipt.json")
		if err := writeJSONFile(receiptPath, receipt); err != nil {
			return err
		}
	}
	if *asJSON {
		return writeJSON(deps.Stdout, receipt)
	}
	if len(candidates) == 0 {
		_, err := fmt.Fprintln(deps.Stdout, "no regenerable intermediates found")
		return err
	}
	for _, candidate := range candidates {
		if _, err := fmt.Fprintf(deps.Stdout, "%s\t%s\n", formatBytes(sizes[candidate]), candidate); err != nil {
			return err
		}
	}
	if *confirm {
		_, err := fmt.Fprintf(deps.Stdout, "removed %d path(s), %s\n", len(removed), formatBytes(removedBytes))
		return err
	}
	_, err = fmt.Fprintf(deps.Stdout, "%s in candidate paths, dry run. Pass --confirm to delete.\n", formatBytes(candidateBytes))
	return err
}

func auditStorage(root string) (storageAuditReport, error) {
	report := storageAuditReport{Schema: storageAuditSchema, Root: root, Entries: []storageEntryReport{}, Undeclared: []storageEntryReport{}}
	declared := map[string]bool{}
	for _, entry := range declaredStorageEntries {
		declared[entry.Name] = true
		path := filepath.Join(root, entry.Subpath)
		bytes, files, exists, err := pathSizeInfo(path)
		if err != nil {
			return storageAuditReport{}, err
		}
		report.Entries = append(report.Entries, storageEntryReport{
			Name: entry.Name, Subpath: entry.Subpath, Class: entry.Class, Regenerable: entry.Regenerable,
			Exists: exists, Bytes: bytes, Files: files,
		})
		report.TotalBytes += bytes
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return storageAuditReport{}, err
	}
	for _, entry := range entries {
		if declared[entry.Name()] || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		bytes, files, _, err := pathSizeInfo(path)
		if err != nil {
			return storageAuditReport{}, err
		}
		report.Undeclared = append(report.Undeclared, storageEntryReport{Name: entry.Name(), Subpath: entry.Name(), Bytes: bytes, Files: files})
		report.TotalBytes += bytes
	}
	sort.Slice(report.Undeclared, func(i, j int) bool { return report.Undeclared[i].Bytes > report.Undeclared[j].Bytes })
	return report, nil
}

func findIntermediateCandidates(root string) ([]string, error) {
	var candidates []string
	for _, dir := range []string{filepath.Join(root, "artifacts"), filepath.Join(root, "work")} {
		if _, err := os.Stat(dir); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if path == dir {
				return nil
			}
			name := entry.Name()
			switch {
			case entry.IsDir() && strings.HasSuffix(name, ".merged"):
				candidates = append(candidates, path)
				return filepath.SkipDir
			case !entry.IsDir() && strings.HasSuffix(name, ".f16.gguf"):
				candidates = append(candidates, path)
			case strings.HasPrefix(name, "smoke-"):
				candidates = append(candidates, path)
				if entry.IsDir() {
					return filepath.SkipDir
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(candidates)
	return candidates, nil
}

func pathSizeInfo(path string) (bytes, files int64, exists bool, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, false, nil
		}
		return 0, 0, false, err
	}
	exists = true
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, 0, true, nil
	}
	if !info.IsDir() {
		return info.Size(), 1, true, nil
	}
	err = filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		bytes += info.Size()
		files++
		return nil
	})
	return bytes, files, exists, err
}

func pathSize(path string) (int64, error) {
	bytes, _, _, err := pathSizeInfo(path)
	return bytes, err
}

func formatBytes(bytes int64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case bytes >= gib:
		return fmt.Sprintf("%.2f GiB", float64(bytes)/float64(gib))
	case bytes >= mib:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/float64(mib))
	case bytes >= kib:
		return fmt.Sprintf("%.1f KiB", float64(bytes)/float64(kib))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
