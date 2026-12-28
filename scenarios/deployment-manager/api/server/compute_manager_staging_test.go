package server

import (
	"context"
	"os"
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/serviceprincipal"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/proto"
)

func TestManagedStagingCredentialDeclaration(t *testing.T) {
	data, err := os.ReadFile("../../.vrooli/service-principals.json")
	if err != nil {
		t.Fatal(err)
	}
	declarations, err := serviceprincipal.ParseDeclarations(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range declarations {
		if d.Name != deploymentManagerComputeLifecyclePrincipal {
			continue
		}
		if d.Resource != computeLifecycleResource || d.Audience != serviceprincipal.AudiencePrefix+computeLifecycleResource || !slices.Equal(d.Scopes, []string{computeLifecycleScope}) {
			t.Fatal("staging owner, registered resource or exact lifecycle scope do not match")
		}
		if serviceprincipal.CredentialIdentity(d.Name, d.Resource) != "scenario-authenticator/service-principal/deployment-manager-compute-lifecycle/compute-manager-deployment-lifecycle" {
			t.Fatal("wrong operator credential identity")
		}
		return
	}
	t.Fatal("missing staging lifecycle principal")
}

type currentStagingServer struct {
	acquireCMFixture
	current *instancev1.GetInstanceResponse
}

func (s *currentStagingServer) GetInstance(_ context.Context, req *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error) {
	if req.Msg.Id != s.instance.Id {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(s.current), nil
}

func TestManagedStagingReaderRequiresOneUnchangedServer(t *testing.T) {
	join := readyOrPendingEnrollment("join", instancev1.EnrollmentState_ENROLLMENT_STATE_READY, "server")
	original := &instancev1.Instance{Id: join.InstanceId, ProviderInstanceId: "provider-id", BridgeMachineId: "server", RemainingSeconds: 3598}
	s := &currentStagingServer{acquireCMFixture: acquireCMFixture{instance: original, enrollment: join}}
	for name, mutate := range map[string]func(*instancev1.GetInstanceResponse){
		"countdown": func(c *instancev1.GetInstanceResponse) { c.Instance.RemainingSeconds-- },
		"retiring": func(c *instancev1.GetInstanceResponse) {
			c.ReleaseReceipt = &instancev1.ReleaseReceipt{State: instancev1.ReleaseState_RELEASE_STATE_PENDING}
		},
		"wrong machine":         func(c *instancev1.GetInstanceResponse) { c.Instance.BridgeMachineId = "other" },
		"wrong provider server": func(c *instancev1.GetInstanceResponse) { c.Instance.ProviderInstanceId = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			s.current = &instancev1.GetInstanceResponse{Instance: proto.CloneOf(original)}
			mutate(s.current)
			reply, err := readStagingTarget(t.Context(), s, join.IdempotencyKey, join.InstanceId)
			if name == "countdown" {
				if err != nil || reply.Instance.RemainingSeconds != 3597 {
					t.Fatal("lost current lease reading", err)
				}
			} else if err == nil || reply != nil {
				t.Fatal("unsafe server was returned")
			}
		})
	}
	if s.acquireCalls+s.enrollCalls+s.renewalCalls+s.requestCalls != 0 {
		t.Fatal("read-back tried to mutate a server")
	}
}
