package surfaces

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestComputeLinkNamesOnlyARunningComputeManager(t *testing.T) {
	ask := func(port int, portErr error, target string) (string, error) {
		s := &service{scenarioPort: func(context.Context, string, string) (int, error) { return port, portErr }}
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = "localhost:8081"
		out, err := s.computeLink(nil, request{Request: req})
		if err != nil {
			return "", err
		}
		return jsonText(t, out), nil
	}

	out, err := ask(22991, nil, "/compute")
	require.NoError(t, err)
	require.JSONEq(t, `{"manager_url":"http://localhost:22991"}`, out)

	out, err = ask(0, errors.New("not running"), "/compute")
	require.NoError(t, err)
	require.JSONEq(t, `{}`, out)

	_, err = ask(22991, nil, "/compute?manage=1")
	require.ErrorIs(t, err, errInvalid)
}

func jsonText(t *testing.T, value any) string {
	t.Helper()
	payload, err := json.Marshal(value)
	require.NoError(t, err)
	return string(payload)
}
