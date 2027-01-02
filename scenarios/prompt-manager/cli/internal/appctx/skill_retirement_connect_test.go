package appctx

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	skillsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills"
	skillsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills/skills_v1connect"
	"google.golang.org/protobuf/proto"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCallSkillsRetireRoutesReviewedPayloadToConnectRPC(t *testing.T) {
	client := skillsconnect.NewSkillsServiceClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Path != "/vrooli.prompt_manager.v1.skills.SkillsService/RetireSkill" {
			t.Errorf("unexpected Connect request: %s %s", req.Method, req.URL.Path)
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		var got skillsv1.RetireSkillRequest
		if err := proto.Unmarshal(body, &got); err != nil {
			t.Errorf("decode Connect request: %v", err)
		} else if got.GetId() != "retire-demo" || got.GetActor() != "reviewer" || got.GetUsageReads_90D() != 0 || !got.GetExternalCallersReviewed() {
			t.Errorf("unexpected retirement request: %+v", &got)
		}
		response, err := proto.Marshal(&skillsv1.RetireSkillResponse{Id: "retire-demo", Status: "retired"})
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/proto"}}, Body: io.NopCloser(bytes.NewReader(response)), Request: req}, nil
	})}, "http://prompt-manager.test")
	payload := map[string]any{"actor": "reviewer", "reason": "no callers", "graphInboundEdges": 0, "repositoryMentions": 0, "usageReads90d": 0, "externalCallersReviewed": true, "externalCallerCount": 0, "evidenceRefs": []string{"graph:inventory", "repository:inventory", "usage:inventory", "external-callers:inventory"}}
	response, handled, err := callSkills(context.Background(), client, http.MethodPost, []string{"skills", "retire-demo", "retire"}, nil, payload)
	if err != nil || !handled {
		t.Fatalf("callSkills retire route: handled=%t err=%v", handled, err)
	}
	if len(response) == 0 {
		t.Fatalf("unexpected response body: %s", response)
	}
}
