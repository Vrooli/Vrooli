package components

import (
	"testing"

	"github.com/stretchr/testify/require"

	componentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components"
)

// A retry after success must read as the same success, and say it changed nothing.
func TestDraftPublishReportsARetryAsAlreadyPublished(t *testing.T) {
	h := &handlers{}
	msg := &componentsv1.PublishComponentVersionResponse{
		Component:   &componentsv1.Component{LibraryId: "lib:Panel"},
		Version:     &componentsv1.ComponentVersion{Version: "1.0.14"},
		PreviewPath: "/preview/x", ArtifactPaths: []string{"components/Panel/versions/1.0.14/Panel.tsx"},
	}
	fresh := h.versionPublishReport(nil, msg)
	require.Equal(t, []string{"Published lib:Panel@1.0.14."}, fresh.Result)
	require.NotEmpty(t, fresh.Changes)

	msg.AlreadyPublished = true
	retry := h.versionPublishReport(nil, msg)
	require.Equal(t, []string{"Already published lib:Panel@1.0.14; nothing changed."}, retry.Result)
	require.Empty(t, retry.Changes)
}
