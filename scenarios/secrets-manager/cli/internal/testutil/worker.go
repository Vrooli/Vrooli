package testutil

import (
	"encoding/base64"
	"testing"

	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
)

// Worker isolates the HTTP fixture from the live credential broker. The
// deliberately expired, unsigned baseline tests forwarding only.
func Worker(t *testing.T) string {
	t.Helper()
	cliapptest.IsolateAgentEnvironment(t)
	encode := base64.RawURLEncoding.EncodeToString
	token := encode([]byte(`{"run_id":"test-worker","iat":1,"exp":2}`)) + "." + encode(make([]byte, 32))
	t.Setenv(cliutil.EnvIdentityToken, token)
	return token
}
