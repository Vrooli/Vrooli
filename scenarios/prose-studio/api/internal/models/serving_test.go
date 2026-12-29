package models

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog/catalog_v1connect"
	inference "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	inv "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory/inventory_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type pilot struct {
	fallback bool
	value    string
	catalog_v1connect.UnimplementedCatalogServiceHandler
	inventory_v1connect.UnimplementedInventoryServiceHandler
	inference_v1connect.UnimplementedInferenceServiceHandler
}

const pilotRole = "prose.private.voice-pilot"

// validProvenance mirrors ai-provider-go/routing.ValidPrivacyProvenance so the
// isolated pilot fixture enforces the same AI Gateway request contract.
func validProvenance(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		if (c == '_' || c == '-' || c == '.' || c == ':' || c == '/') && i > 0 {
			continue
		}
		return false
	}
	return true
}

func (p *pilot) GetCapabilityCatalog(context.Context, *connect.Request[catalog.GetCapabilityCatalogRequest]) (*connect.Response[common.AIGatewayCapabilityCatalog], error) {
	routes := []*common.AIGatewayRoleCandidate{{Provider: "ollama", ResourceRole: pilotRole}}
	if p.fallback {
		routes = append(routes, &common.AIGatewayRoleCandidate{Provider: "external", ResourceRole: "write.default"})
	}
	return connect.NewResponse(&common.AIGatewayCapabilityCatalog{Providers: []*common.AIGatewayProvider{{Id: "ollama", Locality: "local"}}, Roles: []*common.AIGatewayRole{{Id: pilotRole, Candidates: routes}}}), nil
}
func (*pilot) ListProviderRoles(context.Context, *connect.Request[inv.ListProviderRolesRequest]) (*connect.Response[inv.ListProviderRolesResponse], error) {
	return connect.NewResponse(&inv.ListProviderRolesResponse{Roles: []*inv.ProviderRole{{Provider: "ollama", Locality: "local", Role: pilotRole, Model: "garden-1", Status: "available"}}}), nil
}

func (p *pilot) Run(_ context.Context, q *connect.Request[inference.RunRequest]) (*connect.Response[inference.RunResponse], error) {
	if q.Msg.Role != pilotRole || q.Msg.Profile != shared.Profile_PROFILE_LOCAL_ONLY || q.Msg.PrivacyClass != shared.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL || !validProvenance(q.Msg.GetPrivacyProvenance()) {
		return nil, errors.New("runtime route mismatch")
	}
	value := p.value
	if value == "" {
		value = "Please " + q.Msg.Source
	}
	return connect.NewResponse(&inference.RunResponse{Validated: true, ValueJson: encode(object{"text": value}), Provider: "ollama", Model: "garden-1"}), nil
}
func TestPrivateVoicePilot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MODEL_FORGE_ROOT", root)
	t.Setenv("PROSE_STUDIO_SERVING", "on")
	server := http.NewServeMux()
	owner := &pilot{}
	server.Handle(catalog_v1connect.NewCatalogServiceHandler(owner))
	server.Handle(inventory_v1connect.NewInventoryServiceHandler(owner))
	server.Handle(inference_v1connect.NewInferenceServiceHandler(owner))
	endpoint := httptest.NewServer(server)
	defer endpoint.Close()
	t.Setenv("AI_GATEWAY_URL", endpoint.URL)
	db := catalogDB(t)
	c := client{mux: http.NewServeMux(), t: t}
	Register(c.mux, db)
	set := c.call("POST", "corpora", object{"name": "Garden"}, 200)["id"].(string)
	c.revision = 1
	path := "corpora/" + set + "/samples"
	c.call("POST", path, object{"text": "The gate is open."}, 200)
	c.revision++
	sid := c.call("GET", path, nil, 200)["items"].([]any)[0].(object)["id"].(string)
	_, e := db.Exec("CREATE TABLE desk_pieces(owner TEXT,id TEXT,text TEXT); INSERT INTO desk_pieces VALUES('local','piece','Unedited draft.'),('local','other','Second draft.')")
	require.NoError(t, e)
	id := "voice-pilot"
	sha := checksum("plan")
	_, e = db.Exec("INSERT INTO training_snapshots(manifest,corpus) VALUES('pilot',?)", set)
	require.NoError(t, e)
	_, e = db.Exec("INSERT INTO training_jobs(id,manifest,plan) VALUES(?,'pilot','plan')", id)
	require.NoError(t, e)
	artifact := filepath.Join(root, "adapter_model.safetensors")
	require.NoError(t, os.WriteFile(artifact, []byte("fixture"), 0600))
	job := jobRecord{ID: id, State: "evaluated", SHA: sha}
	job.Result.Artifact.Files = []artifactFile{{artifact, checksum("fixture")}}
	var calls []string
	s := trainingStore{db, func(ctx context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args[1])
		switch args[1] {
		case "verify", "evaluate":
			return []byte("{}"), nil
		case "promote":
			return []byte(encode(object{"variant": object{"id": id, "job_id": id, "role": pilotRole, "plan_sha256": sha}})), nil
		case "check":
			return []byte(encode(object{"support": object{"target": "ollama", "mode": "derived_model"}, "adapter": object{"ready": true, "job_id": id, "artifact": object{"files": job.Result.Artifact.Files}}})), nil
		}
		return nil, errors.New("unexpected command")
	}}
	result := evaluation{ID: id, Candidate: checksum("fixture"), Cases: []comparisonCase{{ID: "garden", Candidate: "Unrelated model output."}}}
	original := map[string]string{"garden": "use the front gate."}
	_, e = s.promote(t.Context(), job, result, original, "pilot", "gate")
	require.ErrorContains(t, e, "canary")
	require.Equal(t, []string{"verify"}, calls)
	result.Cases[0].Candidate = "Please use the front gate."
	v, e := s.promote(t.Context(), job, result, original, "pilot", "gate")
	require.NoError(t, e)
	t.Log("isolated owner protocol fixture", encode(v))
	route := "drafts/piece/voice"
	request := object{"jobId": id, "receipt": v.Receipt}
	c.call("PUT", route, object{"jobId": id, "receipt": checksum("changed")}, 409)
	c.call("PUT", route, request, 200)
	b, e := BoundVoice(t.Context(), db, "piece")
	require.NoError(t, e)
	verified, e := VerifyBinding(t.Context(), db, b)
	require.NoError(t, e)
	require.Equal(t, v, verified)
	require.Nil(t, c.call("GET", "drafts/other/voice", nil, 200)["jobId"])
	c.call("DELETE", route, nil, 200)
	_, e = VerifyBinding(t.Context(), db, b)
	require.Error(t, e)
	require.Equal(t, id, c.call("POST", route+"/rollback", nil, 200)["jobId"])
	corrupted := v
	corrupted.Model = "another-model"
	_, e = db.Exec("UPDATE training_voices SET payload=?", encode(storedVoice{corrupted, artifact}))
	require.NoError(t, e)
	_, e = VerifyBinding(t.Context(), db, b)
	require.Error(t, e)
	raw := encode(storedVoice{v, artifact})
	_, e = db.Exec("UPDATE training_voices SET payload=?", raw)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(artifact, []byte("changed"), 0600))
	_, e = VerifyBinding(t.Context(), db, b)
	require.Error(t, e)
	require.NoError(t, os.WriteFile(artifact, []byte("fixture"), 0600))
	_, e = VerifyBinding(t.Context(), db, b)
	require.NoError(t, e)
	c.call("POST", path+"/"+sid+"/withdraw", nil, 200)
	_, e = VerifyBinding(t.Context(), db, b)
	require.Error(t, e)
	c.call("PUT", route, request, 409)
	var text string
	require.NoError(t, db.QueryRow("SELECT text FROM desk_pieces WHERE id='piece'").Scan(&text))
	require.Equal(t, "Unedited draft.", text)
	t.Log("rejected mismatched canary, modified receipts and withdrawn lineage; attach, detach and rollback left draft text unchanged")
}

func TestCanaryRejectsMeaninglessOutput(t *testing.T) {
	owner := &pilot{value: "The gate was repaired."}
	mux := http.NewServeMux()
	mux.Handle(catalog_v1connect.NewCatalogServiceHandler(owner))
	mux.Handle(inventory_v1connect.NewInventoryServiceHandler(owner))
	mux.Handle(inference_v1connect.NewInferenceServiceHandler(owner))
	server := httptest.NewServer(mux)
	defer server.Close()
	t.Setenv("AI_GATEWAY_URL", server.URL)
	route := localModel{Provider: "ollama", ResourceRole: pilotRole, Model: "garden-1"}
	require.NoError(t, canary(t.Context(), route, "The gate was repaired.", "The gate was repaired."))
	require.ErrorContains(t, canary(t.Context(), route, "The gate was repaired.", ">"), "canary")
	for _, meaningless := range []string{"", "   ", ">", "... !!!", `{"text":"`} {
		owner.value = meaningless
		err := canary(t.Context(), route, "The gate was repaired.", "The gate was repaired.")
		require.ErrorContains(t, err, "canary")
	}
	owner.value = ">"
	require.ErrorContains(t, canary(t.Context(), route, "The gate was repaired.", ">"), "canary")
}

func TestPrivateRouteRejectsFallback(t *testing.T) {
	t.Setenv("PROSE_STUDIO_SERVING", "on")
	mux := http.NewServeMux()
	owner := &pilot{fallback: true}
	mux.Handle(catalog_v1connect.NewCatalogServiceHandler(owner))
	mux.Handle(inventory_v1connect.NewInventoryServiceHandler(owner))
	server := httptest.NewServer(mux)
	defer server.Close()
	t.Setenv("AI_GATEWAY_URL", server.URL)
	_, err := privateRoute(t.Context(), "voice-pilot")
	require.Error(t, err)
}
