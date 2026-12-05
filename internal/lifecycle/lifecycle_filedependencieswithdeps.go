package lifecycle

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
)

func fileDependenciesWithDeps(packageJSON string, deps hostProbeDeps) ([]fileDependencySpec, error) {
	data, err := deps.readFile(packageJSON)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var doc struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	specs := []fileDependencySpec{}
	for _, deps := range []map[string]string{
		doc.Dependencies,
		doc.DevDependencies,
		doc.PeerDependencies,
		doc.OptionalDependencies,
	} {
		for name, value := range deps {
			if strings.HasPrefix(value, "file:") {
				specs = append(specs, fileDependencySpec{Name: name, Spec: value})
			}
		}
	}
	sort.Slice(specs, func(i, j int) bool {
		if specs[i].Spec != specs[j].Spec {
			return specs[i].Spec < specs[j].Spec
		}
		return specs[i].Name < specs[j].Name
	})
	return specs, nil
}
