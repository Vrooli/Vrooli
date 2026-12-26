package cliutil

import (
	"connectrpc.com/connect"
	"errors"
	"strings"
	"testing"
)

func TestDiscoveryHintOnlyOnUnavailable(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeUnavailable, connect.CodePermissionDenied, connect.CodeCanceled, connect.CodeResourceExhausted, connect.CodeUnauthenticated} {
		err := ResearchError("lookup", connect.NewError(code, errors.New("failure")))
		if strings.Contains(err.Error(), "browser-agent-access") != (code == connect.CodeUnavailable) {
			t.Fatal(err)
		}
	}
}
