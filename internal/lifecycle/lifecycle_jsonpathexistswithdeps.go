package lifecycle

import (
	"encoding/json"
	"strconv"
	"strings"
)

func jsonPathExistsWithDeps(filePath, spec string, deps hostProbeDeps) (bool, error) {
	parts := strings.SplitN(spec, ":", lifecycleParameterA)
	if len(parts) != lifecycleParameterA {
		return false, nil
	}

	data, err := deps.readFile(filePath)
	if err != nil {
		return false, nil
	}

	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return false, err
	}

	current := value
	for _, segment := range strings.Split(parts[1], ".") {
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[segment]
			if !ok {
				return false, nil
			}
			current = next
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(typed) {
				return false, nil
			}
			current = typed[index]
		default:
			return false, nil
		}
	}
	return current != nil, nil
}
