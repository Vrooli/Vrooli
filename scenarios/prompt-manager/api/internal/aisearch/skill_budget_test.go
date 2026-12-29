package aisearch

import (
	"context"
	"testing"
	"time"

	"prompt-manager/internal/search"
	"prompt-manager/internal/skills"
)

type waitingSkillEmbedder struct{ calls int }

func (*waitingSkillEmbedder) Available(context.Context) bool { return true }
func (e *waitingSkillEmbedder) Embed(ctx context.Context, _ string) ([]float64, error) {
	e.calls++
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestSkillIdentityAndSemanticBudget(t *testing.T) {
	st := NewMockSkillStore()
	st.skills["tools"] = []skills.Metadata{{ID: "build-ui", Name: "Build interface"}}
	embed := &waitingSkillEmbedder{}
	svc := NewService(embed, nil, st, search.NewService(st), 0)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	hit, err := svc.Search(ctx, "build-ui", 1)
	if err != nil || embed.calls != 0 || len(hit.Results) != 1 || hit.Results[0].ID != "build-ui" || hit.Results[0].Folder != "tools" {
		t.Fatalf("exact lookup %v %v calls=%d", hit, err, embed.calls)
	}
	ctx2, stop := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer stop()
	hit, err = svc.Search(ctx2, "Build interface", 1)
	if err != nil || ctx2.Err() != nil || embed.calls != 1 || len(hit.Results) != 1 || hit.Results[0].ID != "build-ui" {
		t.Fatalf("fallback %v %v calls=%d", hit, err, embed.calls)
	}
	stop()
	if _, err = svc.Search(ctx2, "build-ui", 1); err != context.Canceled {
		t.Fatalf("cancelled lookup returned %v", err)
	}
}
