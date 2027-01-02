package nodes

import (
	"testing"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	"google.golang.org/protobuf/proto"
)

// A new name alone takes no right away.
func TestAnUpdateKeepsWhatIsLeftOut(t *testing.T) {
	node := &registryv1.Node{Id: "n", Name: "office", Endpoint: "here", Capabilities: []string{"a"}, Scopes: []string{"*"}, Revision: "r", Kind: registryv1.NodeKind_NODE_KIND_AGENT, OwnerRevision: 4}
	change := func(flags map[string]string) *registryv1.UpdateNodeRequest {
		request := updated(node, func(name string) string { return flags[name] })
		if request.GetRequestId() == "" || request.GetExpectedRevision() != 4 {
			t.Errorf("it does not name what it changes: %v", request)
		}
		request.RequestId, request.ExpectedRevision = "", nil
		return request
	}
	want := &registryv1.UpdateNodeRequest{Id: "n", Name: "study", Endpoint: "here", Capabilities: []string{"a"}, Scopes: []string{"*"}, Revision: "r", Kind: registryv1.NodeKind_NODE_KIND_AGENT}
	if got := change(map[string]string{"name": "study"}); !proto.Equal(got, want) {
		t.Errorf("a new name: %v", got)
	}
	want.Name, want.Scopes = "office", []string{"*:read"}
	if got := change(map[string]string{"scopes": "*:read"}); !proto.Equal(got, want) {
		t.Errorf("a limit: %v", got)
	}
}
