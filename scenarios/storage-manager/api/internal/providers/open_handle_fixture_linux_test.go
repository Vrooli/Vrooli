package providers

import (
	"os"
	"strconv"
)

func scanTestProcessHandles(root string, skipNonDumpable bool) (map[string]struct{}, bool) {
	return scanOpenHandlePaths(root, skipNonDumpable, []string{strconv.Itoa(os.Getpid())})
}
