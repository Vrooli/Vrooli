package adapters

import (
	"bufio"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Go's relative coverage patterns can instrument locally replaced modules.
// Coverage floors apply only to the measured workspace's own source files.
func goCoverageScope(root string) func(string) bool {
	module := goCoverageModulePath(root)
	if module == "" {
		// Standalone profiles may be imported without a module directory.
		return func(string) bool { return true }
	}
	directories := map[string]bool{".": true}
	var inModule func(string) bool
	inModule = func(dir string) bool {
		if ok, checked := directories[dir]; checked {
			return ok
		}
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir), "go.mod"))
		ok := os.IsNotExist(err) && inModule(path.Dir(dir))
		directories[dir] = ok
		return ok
	}
	return func(name string) bool {
		relative, ok := strings.CutPrefix(name, module+"/")
		if !ok || !filepath.IsLocal(filepath.FromSlash(relative)) || path.Clean(relative) != relative {
			return false
		}
		return inModule(path.Dir(relative))
	}
}

func goCoverageModulePath(root string) string {
	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(io.LimitReader(f, 1<<20))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 || fields[0] != "module" {
			continue
		}
		if strings.HasPrefix(fields[1], `"`) {
			module, _ := strconv.Unquote(fields[1])
			return module
		}
		return fields[1]
	}
	return ""
}
