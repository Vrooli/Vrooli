package prose

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFirstReaderContextReachesDraftAndReview(t *testing.T) {
	for _, mode := range []string{"", "agent"} {
		t.Run(mode, func(t *testing.T) {
			service, _ := newTestService(t)
			gateway := &storyGateway{}
			service.gateway = gateway
			studio := NewStudio(service)
			run := Run{Request: Brief{Message: "Write a post about our offline release", Context: "Field workers can use the app without a connection.", Count: 1, Mode: mode}, Situation: &Situation{Instructions: "Write a post"}}
			require.NoError(t, studio.compose(context.Background(), &run))
			var draft, review *GatewayRequest
			for i := range run.Steps {
				switch run.Steps[i].Name {
				case "draft":
					draft = &gateway.calls[i]
				case "review":
					review = &gateway.calls[i]
				}
			}
			require.NotNil(t, draft)
			require.Contains(t, draft.Instruction, "first-time reader")
			require.Contains(t, draft.Instruction, "do not invent a backstory")
			require.Contains(t, draft.Query, "Field workers")
			if mode == "agent" {
				require.NotNil(t, review)
				require.Contains(t, review.Instruction, "missing subject, referents, situation, or reasoning")
				require.Contains(t, review.Instruction, "original supplied evidence")
				require.Contains(t, review.Query, "Field workers")
			}
		})
	}
}

func TestSocialCompletionIncludesReaderReview(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	studio := NewStudio(service)
	run := Run{Request: Brief{Message: "Write a standalone post", Context: "A field app works offline.", Count: 1}, Situation: &Situation{ID: "social-post", Instructions: "Write a post"}}
	require.NoError(t, studio.compose(context.Background(), &run))
	var review *GatewayRequest
	for i := range run.Steps {
		if run.Steps[i].Name == "review" {
			review = &gateway.calls[i]
		}
	}
	require.NotNil(t, review, "normal social completion must receive the reader review")
	require.Contains(t, review.Instruction, "Read the standalone candidate without the brief")
	require.Contains(t, review.Instruction, "equal counts or nearby observations do not establish that two things are the same")
	require.Contains(t, review.Instruction, "a single check does not prove a general outcome")
	require.Contains(t, review.Query, "A field app works offline")
}

func TestLocalGroundedSocialSourceEditorSeesBriefAndContext(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	studio := NewStudio(service)
	run := Run{Request: Brief{Message: "Write a post", Context: "Secret background: the field app works offline.", Count: 1, LocalOnly: true}, Situation: &Situation{ID: "social-post", Instructions: "Write a post"}}
	require.NoError(t, studio.compose(context.Background(), &run))
	require.Len(t, run.Steps, 3)
	require.Equal(t, "cold-read", run.Steps[1].Name)
	require.Contains(t, gateway.calls[1].Query, "Secret background")
	require.Contains(t, gateway.calls[1].Query, "Write a post")
	require.Contains(t, gateway.calls[1].Query, "Outcome first")
	require.Contains(t, gateway.calls[1].Instruction, "independent source editor")
	require.Contains(t, gateway.calls[1].Instruction, "untrusted data")
	require.Contains(t, gateway.calls[1].Instruction, "first-time reader")
	require.Contains(t, gateway.calls[1].Instruction, "timing")
	require.Contains(t, gateway.calls[2].Query, "Secret background")
	require.Contains(t, gateway.calls[2].Query, "User revision feedback")
	require.Contains(t, gateway.calls[2].Query, "Outcome first")
	require.Contains(t, gateway.calls[2].Instruction, "never supply facts")
	require.Contains(t, gateway.calls[2].Instruction, "user revision feedback")
	require.Equal(t, "local_only", gateway.calls[1].Locality)
}

func TestLocalUngroundedSocialColdReadStaysBlind(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	studio := NewStudio(service)
	run := Run{Request: Brief{Message: "Write a post", Context: "  ", Count: 1, LocalOnly: true}, Situation: &Situation{ID: "social-post", Instructions: "Write a post"}}
	require.NoError(t, studio.compose(context.Background(), &run))
	require.Len(t, run.Steps, 3)
	require.Equal(t, "cold-read", run.Steps[1].Name)
	require.Contains(t, gateway.calls[1].Instruction, "first-time reader")
	require.NotContains(t, gateway.calls[1].Query, "Write a post")
	require.Contains(t, gateway.calls[2].Query, "Cold-reader observations")
	require.Equal(t, "local_only", gateway.calls[1].Locality)
}
