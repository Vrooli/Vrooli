package repocontract

import "path/filepath"

// InstalledProgram is where an installed program of Vrooli lives in a home. It
// is for a computer that another one looks after: that one may have no Vrooli
// folder, and so no contract to read. Its test holds it to the contract.
func InstalledProgram(home, file string) string {
	return beforeContract(home, filepath.Join("bin", file))
}
