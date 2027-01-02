//go:build !darwin

package service

import (
	"context"
	"errors"
	"io"
)

func UpdatePairedAgent(context.Context, io.Reader, io.Writer) error {
	return errors.ErrUnsupported
}
