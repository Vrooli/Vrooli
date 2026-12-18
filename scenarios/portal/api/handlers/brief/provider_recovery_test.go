package brief

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	agentbrief "github.com/vrooli/agentbrief-go"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
	briefv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/brief"
	briefconnect "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/brief/brief_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/shared"
	internalbrief "portal/internal/brief"
	"portal/internal/integrations/registry"
)

type recoveryHub struct{ calls atomic.Int32 }

func (h *recoveryHub) Query(_ context.Context, _ agentbrief.QueryInput) (agentbrief.QueryResult, error) {
	h.calls.Add(1)
	return agentbrief.QueryResult{Hits: []agentbrief.Item{{ProviderID: "cli-health.commands", Type: "command", Title: "saved task", Snippet: "recover the release checklist", Score: .95, RerankScore: .95}}}, nil
}
func TestBriefRetainsChatWorkAcrossAutomaticSearchProviderLossAndRecovery(t *testing.T) {
	ctx := context.Background()
	dbHandle := db.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, dbHandle, apidb.SchemaProviderFunc(func() string { return internalbrief.Schema() + registry.Schema() })); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	searchAvailable := false
	probeCalls := atomic.Int32{}
	registryService := registry.NewService(registry.Config{Store: registry.NewStore(dbHandle), Clock: clock, Probes: map[registry.IntegrationID]registry.Probe{
		registry.IntegrationSearchHub: registry.ProbeFunc(func(context.Context) registry.ProbeResult {
			probeCalls.Add(1)
			if !searchAvailable {
				return registry.ProbeResult{OK: false, Reason: "synthetic provider loss"}
			}
			return registry.ProbeResult{OK: true}
		}),
	}})
	hub := &recoveryHub{}
	service := internalbrief.NewService(internalbrief.Config{Repository: internalbrief.NewSQLiteRepository(dbHandle, clock), Hub: hub, Registry: registryService, Clock: clock})
	path, rpcHandler := briefconnect.NewBriefServiceHandler(NewHandler(service))
	mux := http.NewServeMux()
	mux.Handle(path, rpcHandler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := briefconnect.NewBriefServiceClient(server.Client(), server.URL)
	request := func() *connect.Request[briefv1.BuildBriefRequest] {
		return connect.NewRequest(&briefv1.BuildBriefRequest{Prompt: "recover the saved release checklist after provider reconnect", Consumer: briefv1.BriefConsumer_BRIEF_CONSUMER_PORTAL_LLM, ChatId: "chat-stable", MessageId: "message-stable", Harness: sharedv1.AgentHarness_AGENT_HARNESS_UNSPECIFIED, SessionRef: "session-stable"})
	}
	failed, err := client.Build(ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	if failed.Msg.GetBrief().GetVerdict() != briefv1.BriefVerdict_BRIEF_VERDICT_WITHHELD_MODE_OFF {
		t.Fatalf("loss verdict = %v", failed.Msg.GetBrief().GetVerdict())
	}
	if !failed.Msg.GetBrief().GetDegraded() || failed.Msg.GetBrief().GetReason() != "search-hub is unavailable; saved brief is withheld until recovery" {
		t.Fatalf("loss state is not explicit: %+v", failed.Msg.GetBrief())
	}
	if hub.calls.Load() != 0 {
		t.Fatalf("Search Hub received %d calls while admission probe reported unavailable", hub.calls.Load())
	}
	var chatID, messageID, sessionRef string
	if err := dbHandle.QueryRowContext(ctx, "SELECT chat_id,message_id,session_ref FROM briefs WHERE id=?", failed.Msg.GetBrief().GetId()).Scan(&chatID, &messageID, &sessionRef); err != nil {
		t.Fatal(err)
	}
	if chatID != "chat-stable" || messageID != "message-stable" || sessionRef != "session-stable" {
		t.Fatalf("saved work references = %q/%q/%q", chatID, messageID, sessionRef)
	}
	searchAvailable = true
	for sample := 1; sample <= 3; sample++ {
		warming, err := registryService.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if warming.ActiveMode != sharedv1.BehaviorMode_BEHAVIOR_MODE_OFF {
			t.Fatalf("recovery sample %d bypassed error-rate gate: %v", sample, warming.ActiveMode)
		}
	}
	recovered, err := client.Build(ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Msg.GetBrief().GetVerdict() != briefv1.BriefVerdict_BRIEF_VERDICT_DELIVER {
		t.Fatalf("recovery verdict = %v; reason=%q", recovered.Msg.GetBrief().GetVerdict(), recovered.Msg.GetBrief().GetReason())
	}
	if recovered.Msg.GetBrief().GetId() == failed.Msg.GetBrief().GetId() {
		t.Fatal("explicit retry replaced retained unavailable brief")
	}
	if recovered.Msg.GetBrief().GetEffectiveQuery() != failed.Msg.GetBrief().GetEffectiveQuery() || hub.calls.Load() != 1 {
		t.Fatalf("retry did not preserve same query or call count: query=%q/%q calls=%d", failed.Msg.GetBrief().GetEffectiveQuery(), recovered.Msg.GetBrief().GetEffectiveQuery(), hub.calls.Load())
	}
	if probeCalls.Load() != 5 {
		t.Fatalf("probe samples = %d, want loss + three warming samples + retry", probeCalls.Load())
	}
	listed, err := client.List(ctx, connect.NewRequest(&briefv1.ListBriefsRequest{Consumer: briefv1.BriefConsumer_BRIEF_CONSUMER_PORTAL_LLM, ChatId: "chat-stable", SessionRef: "session-stable"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Msg.GetBriefs()) != 2 {
		t.Fatalf("retained/recovered briefs = %d, want both records", len(listed.Msg.GetBriefs()))
	}
}
