package auth

import (
	"github.com/vrooli/cli-core/cliapp"
	"testing"
)

func TestScopeTokenRequiresExplicitIdentity(t *testing.T) {
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "agent")
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "local-owner", Bool: true}, {Name: "principal-id"}, {Name: "access-token"}}}
	for _, args := range [][]string{nil, {"--local-owner"}, {"--local-owner", "--principal-id", "another"}, {"--local-owner", "--access-token", "explicit"}, {"--access-token", "explicit"}} {
		ctx, err := cliapp.NewTestRunContextFromArgs(schema, args, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		token, err := scopeToken(ctx)
		if len(args) == 2 {
			if err != nil || token != "explicit" {
				t.Fatal("explicit token rejected")
			}
		} else if err == nil || token != "" {
			t.Fatal("unsafe identity accepted")
		}
	}
}
