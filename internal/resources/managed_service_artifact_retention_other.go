//go:build !linux

package resources

func scanArtifactVersionsInUse(string) map[string]bool {
	return map[string]bool{}
}
