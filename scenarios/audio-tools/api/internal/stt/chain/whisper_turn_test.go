package sttchain

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

type turnProvider struct {
	Provider
	served *activityedge.WhisperInferenceIdentity
}

func (p *turnProvider) Transcribe(context.Context, Request) (*Result, error) {
	return &Result{ManagedWhisper: p.served, Text: "recognized words"}, nil
}

func TestManagedWhisperTurnRejectsLaunchChanges(t *testing.T) {
	admitted := activityedge.WhisperInferenceIdentity{
		OwnerPID: 55, Generation: "one", SelectedModelArtifact: "small-model",
		SelectedModelSHA256: "weights", RuntimeSHA256: "binary",
	}
	worker := &turnProvider{served: &admitted}
	turn := managedWhisperTurn{Provider: worker, identity: admitted}
	require.Equal(t, "whisper-small", turn.Model())
	res, err := turn.Transcribe(t.Context(), Request{})
	require.NoError(t, err)
	require.Equal(t, "recognized words", res.Text)
	for _, change := range []func(*activityedge.WhisperInferenceIdentity){
		func(id *activityedge.WhisperInferenceIdentity) { id.Generation = "two" },
		func(id *activityedge.WhisperInferenceIdentity) { id.SelectedModelSHA256 = "substituted" },
		func(id *activityedge.WhisperInferenceIdentity) { id.RuntimeSHA256 = "updated" },
		func(id *activityedge.WhisperInferenceIdentity) { id.SelectedModelArtifact = "medium-model" },
		func(id *activityedge.WhisperInferenceIdentity) { worker.served = nil },
	} {
		current := admitted
		worker.served = &current
		change(&current)
		res, err = turn.Transcribe(t.Context(), Request{})
		require.ErrorIs(t, err, activityedge.ErrWhisperInferenceIdentity)
		require.Nil(t, res)
		require.Equal(t, "whisper-small", turn.Model())
	}
}
