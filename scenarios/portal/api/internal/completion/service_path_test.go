package completion

import (
	"testing"

	"github.com/stretchr/testify/require"

	internalchat "portal/internal/chat"
)

func TestActivePathRejectsMissingLeafInsteadOfChoosingCurrentLeaf(t *testing.T) {
	messages := []internalchat.Message{{ID: "existing-leaf", Role: internalchat.RoleUser}}
	for _, leafID := range []string{"", " \t\n "} {
		path, err := activePath(messages, leafID)
		require.ErrorIs(t, err, internalchat.ErrInvalidInput)
		require.Nil(t, path)
	}
}
