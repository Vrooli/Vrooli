package studio

import "testing"

func TestWorkLifecycle(t *testing.T) {
	s, ctx := newTestStudio(t)
	w, err := s.CreateWork(ctx, CreateWorkInput{Title: "Lifecycle"})
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"draft", "in_review", "revising", "implementing", "partially_delivered", "complete"} {
		got, err := s.patchWork(ctx, w.ID, workPatch{Lifecycle: &status})
		if err != nil || got.Lifecycle != status {
			t.Fatalf("%s: %v %v", status, got, err)
		}
	}
	invalid := "Approve"
	if _, err := s.patchWork(ctx, w.ID, workPatch{Lifecycle: &invalid}); err == nil {
		t.Fatal("accepted a verdict as work status")
	}
	archived := true
	got, err := s.patchWork(ctx, w.ID, workPatch{Archived: &archived})
	if err != nil || got.Lifecycle != "complete" || !got.Archived {
		t.Fatalf("archive lost lifecycle %v %v", got, err)
	}
}
