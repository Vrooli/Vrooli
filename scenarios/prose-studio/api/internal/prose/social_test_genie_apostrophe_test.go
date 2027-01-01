package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSocialTestGenieAttachmentApostropheFormsEquivalent(t *testing.T) {
	c, ok := audienceCasesByID(audienceAcceptanceCases())["social-test-genie-attachment"]
	require.True(t, ok)

	prefix := "If you lose the terminal after the quiet wait's stderr attachment, that does not mean the run failed or is stuck—the session just detached. "
	suffix := " Run `test-genie runs status --json <scenario> <run-id>` once for durable state and follow the typed nextAction."

	for _, phrase := range []string{"Don't poll.", "Don’t poll.", "Do not poll."} {
		require.Empty(t, validateAudienceDraft(c, prefix+phrase+suffix), "accepts %q", phrase)
	}

	// Negative criteria accept both apostrophe forms equally: a negative phrase
	// without polling advice still misses the do-not-poll requirement, while a
	// direct assurance of non-stuckness is rejected in either form.
	pollingPrefix := "If you lose the terminal after the quiet wait's stderr attachment, that does not mean the run failed or is stuck—the session just detached. Poll `test-genie runs status --json <scenario> <run-id>` once for durable state and follow the typed nextAction."

	noPollPrefix := "If you lose the terminal after the quiet wait's stderr attachment, that does not mean the run failed or is stuck—the session just detached. Run `test-genie runs status --json <scenario> <run-id>` once for durable state and follow the typed nextAction"

	for _, phrase := range []string{".", ", not once.", ", without checking status."} {
		reasons := validateAudienceDraft(c, noPollPrefix+phrase)
		require.Contains(t, strings.Join(reasons, "; "), "missing requirement: do not poll", "rejects %q", phrase)
	}

	for _, phrase := range []string{" Don't poll.", " Don’t poll.", " Do not poll."} {
		require.Empty(t, validateAudienceDraft(c, noPollPrefix+phrase), "accepts %q", phrase)
	}

	local := "Lost your terminal after the quiet wait's stderr attachment? The run isn't stuck or failed; it just detached. Check the durable state with `test-genie runs status --json <scenario> <run-id>` and follow the typed nextAction instead of polling."
	reasons := validateAudienceDraft(c, local)
	joined := strings.Join(reasons, "; ")
	require.Contains(t, joined, "forbidden direct assurance the run is not stuck")
	require.NotContains(t, joined, "missing requirement: do not poll")

	localCurly := "Lost your terminal after the quiet wait's stderr attachment? The run isn’t stuck or failed; it just detached. Check the durable state with `test-genie runs status --json <scenario> <run-id>` and follow the typed nextAction instead of polling."
	reasons = validateAudienceDraft(c, localCurly)
	joined = strings.Join(reasons, "; ")
	require.Contains(t, joined, "forbidden direct assurance the run is not stuck")
	require.NotContains(t, joined, "missing requirement: do not poll")

	// Existing polling rejection still holds.
	reasons = validateAudienceDraft(c, pollingPrefix)
	require.Contains(t, strings.Join(reasons, "; "), "missing requirement: do not poll")
}
