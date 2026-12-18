//go:build !linux

package resources

import (
	"fmt"
	"os"
)

func prepareManagedConsole(string) (*os.File, error) {
	return nil, fmt.Errorf("Pumpkin console requires Linux")
}

func writeManagedConsole(string, string) error {
	return fmt.Errorf("Pumpkin console requires Linux")
}
