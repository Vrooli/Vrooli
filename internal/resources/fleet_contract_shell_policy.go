package resources

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// checkResourceShellPolicy reports every forbidden shell file across the named
// resources. It collects rather than short-circuits: a resource fleet that is
// meant to run on hosts without bash needs the full list in one run, not the
// alphabetically first offender.
func checkResourceShellPolicy(resourceRoot string, names []string) error {
	violations := make([]string, 0)
	for _, name := range names {
		base := filepath.Join(resourceRoot, name)
		walkErr := filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			extension := strings.ToLower(filepath.Ext(path))
			if extension != ".sh" && extension != ".bash" {
				return nil
			}
			rel, relErr := filepath.Rel(filepath.Dir(resourceRoot), path)
			if relErr != nil {
				return relErr
			}
			violations = append(violations, filepath.ToSlash(rel))
			return nil
		})
		if walkErr != nil {
			return fmt.Errorf("scan resource %s for shell files: %w", name, walkErr)
		}
	}
	if len(violations) == 0 {
		return nil
	}
	slices.Sort(violations)
	return fmt.Errorf("resource shell files are forbidden: %s", strings.Join(violations, ", "))
}

func checkManifestImage(path, image string) error {
	if strings.TrimSpace(image) == "" {
		return nil
	}
	if !digestPattern.MatchString(strings.TrimSpace(image)) {
		return fmt.Errorf("%s runtime.image is not pinned by sha256 digest: %q", path, image)
	}
	return nil
}

func checkResourceImages(resourceRoot string) error {
	return filepath.WalkDir(resourceRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == "data" || name == "node_modules" || name == "coverage" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() != "Dockerfile" && !strings.HasSuffix(entry.Name(), ".yaml") && !strings.HasSuffix(entry.Name(), ".yml") {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		lineNumber := 0
		for scanner.Scan() {
			lineNumber++
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			var image string
			switch {
			case strings.HasPrefix(line, "image:"):
				image = strings.TrimSpace(strings.TrimPrefix(line, "image:"))
			case strings.HasPrefix(line, "FROM "):
				image = strings.Fields(strings.TrimPrefix(line, "FROM "))[0]
			default:
				continue
			}
			image = imageReference(image)
			if image == "" || digestPattern.MatchString(image) {
				continue
			}
			return fmt.Errorf("%s:%d image is not pinned by sha256 digest: %q", path, lineNumber, image)
		}
		return scanner.Err()
	})
}

func imageReference(value string) string {
	value = strings.TrimSpace(strings.Trim(value, "'\""))
	if strings.HasPrefix(value, "${") {
		if separator := strings.Index(value, ":-"); separator >= 0 {
			value = value[separator+2:]
			value = strings.TrimSuffix(value, "}")
		}
	}
	return strings.TrimSpace(strings.Trim(value, "'\""))
}

func checkCapabilityContract(root, name string) error {
	path := filepath.Join(root, "resources", name, "config", "capabilities.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	content := string(data)
	if strings.Contains(content, "test_file:") || strings.Contains(content, "endpoint: \"./") {
		return fmt.Errorf("%s retains an unstructured or shell-owned capability entry", path)
	}
	implementationCount := strings.Count(content, "implementation:")
	testCount := strings.Count(content, "test:")
	if implementationCount == 0 || testCount < implementationCount {
		return fmt.Errorf("%s capability commands must declare implementation and test evidence", path)
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "test:") {
			continue
		}
		value := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "test:")), "\"'")
		if strings.HasPrefix(value, "resource.json") {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "resources", name, value)); err != nil {
			return fmt.Errorf("%s capability test %q is missing: %w", path, value, err)
		}
	}
	return nil
}
