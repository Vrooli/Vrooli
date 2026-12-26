package lifecycle

func fileDependencySpecsWithDeps(packageJSON string, deps hostProbeDeps) ([]string, error) {
	dependencies, err := fileDependenciesWithDeps(packageJSON, deps)
	if err != nil {
		return nil, err
	}
	specs := make([]string, 0, len(dependencies))
	for _, dependency := range dependencies {
		specs = append(specs, dependency.Spec)
	}
	return specs, nil
}
