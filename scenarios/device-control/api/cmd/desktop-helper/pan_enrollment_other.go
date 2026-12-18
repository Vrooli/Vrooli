//go:build !linux

package main

import (
	"context"
	"errors"
	"io"
)

func verifyPanEnrollment(context.Context, []string, io.Writer, io.Writer) error {
	return errors.New("Pan AppImage enrollment verification requires Linux")
}
