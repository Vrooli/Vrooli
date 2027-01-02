package ownership_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"compute-manager/internal/ownership"
	"compute-manager/internal/rental"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
)

func changer(t *testing.T, run string, meta map[string]string) rental.Actor {
	t.Helper()
	verified := provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: run, Subject: "owner", ProfileKey: "claude-code", Meta: meta}}, nil
	})
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("X-Agent-Identity-Token", "proof")
	var actor rental.Actor
	provenance.Middleware(verified)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var err error
		actor, err = ownership.Changer(context.WithoutCancel(r.Context()), r.Header)
		require.NoError(t, err)
	})).ServeHTTP(httptest.NewRecorder(), r)
	return actor
}

func TestAProfileAndAPersonsSessionsDoNotShareWhatTheyRented(t *testing.T) {
	attached := map[string]string{"execution_mode": "attached"}
	launched, session := changer(t, "run-1", nil), changer(t, "run-2", attached)
	assert.NotEqual(t, launched.Agent.ID, session.Agent.ID)
	assert.NotEqual(t, launched.Owner, session.Owner)
	assert.Equal(t, "sessions:claude-code", session.Agent.ID)
	assert.Equal(t, "Claude Code sessions you start in Web Console, signed in", session.Agent.Name)
	assert.Equal(t, session.Agent.ID, changer(t, "run-3", attached).Agent.ID, "a new session keeps what the last one rented")
}
