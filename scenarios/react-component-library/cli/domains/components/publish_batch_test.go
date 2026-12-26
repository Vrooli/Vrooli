package components

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParsePublishBatchPinsEveryDraftBeforePublishing(t *testing.T) {
	requests, err := parsePublishBatch([]string{"rcl:Button@2.2.18-draft.1", "rcl:Tabs@1.3.10-draft.2"}, "Review fixes")
	require.NoError(t, err)
	require.Len(t, requests, 2)
	require.Equal(t, "rcl:Button", requests[0].GetComponent())
	require.Equal(t, "2.2.18-draft.1", requests[0].GetDraftVersion())
	require.Equal(t, "1.3.10-draft.2", requests[1].GetDraftVersion())
	require.Equal(t, "Review fixes", requests[1].GetChangelogMd())

	for _, invalid := range []string{"rcl:Tabs", "rcl:Tabs@1.3.10", "rcl:Tabs@foo-draft.1", "rcl:Tabs@1.3.10-draft.1@other"} {
		_, err := parsePublishBatch([]string{"rcl:Button@2.2.18-draft.1", invalid}, "")
		require.ErrorContains(t, err, "expected component@draft-version")
	}
	_, err = parsePublishBatch([]string{"rcl:Tabs@1.3.10-draft.1", "rcl:Tabs@1.3.10-draft.2"}, "")
	require.ErrorContains(t, err, "list each component once")
}
