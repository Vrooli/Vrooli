package access_test

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
)

func TestKitchenOwnerFallbackRequiresTrustedLocalUI(t *testing.T) {
	s := newStack(t, authn.Config{}, nil)
	for _, tc := range []struct {
		name    string
		headers map[string]string
		code    connect.Code
	}{
		{"another origin", map[string]string{"Origin": "https://other.example"}, connect.CodePermissionDenied},
		{"another site", map[string]string{"Sec-Fetch-Site": "cross-site"}, connect.CodePermissionDenied},
		{"unverified assertion", map[string]string{"Cf-Access-Jwt-Assertion": "unverified"}, connect.CodeUnauthenticated},
		{"bad token", map[string]string{"Authorization": "Bearer invalid"}, connect.CodeUnauthenticated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.client(tc.headers).CreateWorkspace(t.Context(), connect.NewRequest(&workspacev1.CreateWorkspaceRequest{Name: "Not permitted"}))
			if connect.CodeOf(err) != tc.code || len(s.repo.items) != 0 {
				t.Fatalf("attempt = %v, kitchens = %d", err, len(s.repo.items))
			}
		})
	}
	local := s.client(map[string]string{"Origin": "http://localhost:20002", "X-Forwarded-Host": "localhost:20002", "X-Forwarded-For": "127.0.0.1", "Sec-Fetch-Site": "same-origin"})
	createWorkspace(t, local, "My kitchen")
}
