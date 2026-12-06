package connecterrors

import (
	"bytes"
	"errors"
	"log"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
)

func TestMapReportsOnlyInternalFailures(t *testing.T) {
	var output bytes.Buffer
	logger := log.New(&output, "", 0)
	boom := errors.New("database unavailable")

	mapped := Map(boom, func(error) error {
		return connect.NewError(connect.CodeInternal, boom)
	}, logger, "runs.Get")
	require.Equal(t, connect.CodeInternal, connect.CodeOf(mapped))
	require.Contains(t, output.String(), "runs.Get: database unavailable")

	output.Reset()
	notFound := errors.New("missing")
	mapped = Map(notFound, func(error) error {
		return connect.NewError(connect.CodeNotFound, notFound)
	}, logger, "runs.Get")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(mapped))
	require.Empty(t, output.String())
}

func TestMapPreservesNilAndMappedIdentity(t *testing.T) {
	require.NoError(t, Map(nil, func(error) error { return nil }, nil, "unused"))

	original := connect.NewError(connect.CodeNotFound, errors.New("missing"))
	require.Same(t, original, Map(errors.New("missing"), func(error) error { return original }, nil, "unused"))
}
