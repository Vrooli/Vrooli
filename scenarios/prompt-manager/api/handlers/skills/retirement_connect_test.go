package skills

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	skillsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills"
	skillsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills/skills_v1connect"
	domain "prompt-manager/internal/skills"
	"prompt-manager/internal/store"
)

type retirementConnectMetrics struct{}

func (retirementConnectMetrics) Get(string) (*domain.SkillMetrics, error) {
	return &domain.SkillMetrics{UsageCount: 0}, nil
}
func (retirementConnectMetrics) RecordUsage(string) (int, time.Time, error) {
	return 0, time.Time{}, nil
}
func (retirementConnectMetrics) SetRating(string, int, *string) error { return nil }
func (retirementConnectMetrics) Delete(string) error                  { return nil }

func TestRetireAndRestoreSkillsConnectContract(t *testing.T) {
	config := t.TempDir()
	if err := os.MkdirAll(filepath.Join(config, "skills", "packs", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveJSON(filepath.Join(config, "skills", "_pack-order.json"), &store.PackOrder{ActivePacks: []string{"core"}}); err != nil {
		t.Fatal(err)
	}
	files := store.NewFileSkillStore(config)
	if err := files.Create(context.Background(), "core", &store.Skill{ID: "retire-connect-demo", Name: "Retirement fixture", Status: store.StatusActive}, "content"); err != nil {
		t.Fatal(err)
	}
	handlers := domain.NewHandlers(domain.NewStoreAdapter(files, store.NewFileContentIO()), retirementConnectMetrics{}, config)
	_, mounted := NewConnectMount(handlers)
	server := httptest.NewServer(mounted)
	defer server.Close()
	client := skillsconnect.NewSkillsServiceClient(server.Client(), server.URL)

	request := &skillsv1.RetireSkillRequest{Id: "retire-connect-demo", Actor: "reviewer", Reason: "no active callers", GraphInboundEdges: 0, RepositoryMentions: 0, UsageReads_90D: 0, ExternalCallersReviewed: true, ExternalCallerCount: 0, EvidenceRefs: []string{"graph:inventory", "repository:inventory", "usage:inventory", "external-callers:inventory"}}
	request.EvidenceRefs = request.EvidenceRefs[:3]
	if _, err := client.RetireSkill(context.Background(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("incomplete retirement evidence should be rejected as invalid argument, got %v", err)
	}
	request.EvidenceRefs = append(request.EvidenceRefs, "external-callers:inventory")
	if _, err := client.RetireSkill(context.Background(), connect.NewRequest(request)); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if _, err := files.Get(context.Background(), request.GetId()); err == nil {
		t.Fatal("retired skill is still active")
	}
	if _, err := client.RestoreRetiredSkill(context.Background(), connect.NewRequest(&skillsv1.RestoreRetiredSkillRequest{Id: request.GetId(), Actor: "reviewer", Reason: "caller inventory changed"})); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := files.Get(context.Background(), request.GetId()); err != nil {
		t.Fatalf("restored skill is not active: %v", err)
	}
}
