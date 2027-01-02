package nodedelivery

import (
	"context"
	"fmt"
	"strings"

	"secrets-manager/cli/internal/support"

	credentialclient "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant"

	"github.com/vrooli/cli-core/cliapp"
)

func Register(_ *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "node-delivery",
		Description: "Manage credential delivery to paired Vrooli Bridge nodes",
		Subcommands: []cliapp.Command{
			{Name: "create", Description: "Authorize credential delivery to a paired node", Run: runCreate},
			{Name: "list", Description: "List delivery metadata and acknowledgements", Run: runList},
			{Name: "revoke", Description: "Revoke delivery and request removal from the node", Run: runRevoke},
			{Name: "rotate", Description: "Increment an address generation and fan out the new value", Run: runRotate},
		},
	}
}

func runCreate(args []string) error {
	fs := support.NewFlagSet("node-delivery create")
	nodeID := fs.String("node", "", "paired node identifier")
	logicalID := fs.String("identity", "", "credential logical identity")
	field := fs.String("field", "", "credential field")
	grantClass := fs.String("class", "", "delivery class: infrastructure, per_install_generated, user_prompt, or remote_fetch")
	retention := fs.String("retention", "", "delivery retention: durable or ephemeral")
	generation := fs.Int64("generation", 1, "current credential generation")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*nodeID) == "" || strings.TrimSpace(*logicalID) == "" || strings.TrimSpace(*field) == "" || strings.TrimSpace(*grantClass) == "" || strings.TrimSpace(*retention) == "" {
		return fmt.Errorf("node-delivery create requires --node, --identity, --field, --class, and --retention")
	}
	client, err := newBridgeClient()
	if err != nil {
		return err
	}
	grant, err := client.Create(context.Background(), &credentialclient.CreateGrantRequest{NodeId: *nodeID, LogicalId: *logicalID, Field: *field, Class: *grantClass, Retention: *retention, Generation: *generation})
	if err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, grant, cliapp.MutationReport{Result: []string{fmt.Sprintf("Delivery %s authorized. Only metadata was returned.", grant.GetId())}})
}

func runList(args []string) error {
	fs := support.NewFlagSet("node-delivery list")
	nodeID := fs.String("node", "", "filter to one paired node")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	client, err := newBridgeClient()
	if err != nil {
		return err
	}
	grants, err := client.List(context.Background(), *nodeID)
	if err != nil {
		return err
	}
	results := make([]string, 0, len(grants))
	for _, grant := range grants {
		results = append(results, fmt.Sprintf("%s | node=%s | %s:%s | class=%s | retention=%s | generation=%d | acked=%d", grant.GetId(), grant.GetNodeId(), grant.GetLogicalId(), grant.GetField(), grant.GetClass(), grant.GetRetention(), grant.GetGeneration(), grant.GetAckedGeneration()))
	}
	return support.PrintList(jsonOutput, grants, cliapp.ListReport{Summary: []string{fmt.Sprintf("Active deliveries: %d", len(grants)), "Values are never returned by this command"}, ResultsHeading: "Node deliveries", Results: results})
}

func runRevoke(args []string) error {
	fs := support.NewFlagSet("node-delivery revoke")
	id := fs.String("id", "", "delivery identifier")
	yes := fs.Bool("yes", false, "confirm revocation")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return fmt.Errorf("node-delivery revoke requires --id")
	}
	if !*yes {
		return fmt.Errorf("node-delivery revoke requires --yes")
	}
	client, err := newBridgeClient()
	if err != nil {
		return err
	}
	grant, err := client.Revoke(context.Background(), *id)
	if err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, grant, cliapp.MutationReport{Result: []string{fmt.Sprintf("Delivery %s revoked. Node purge requested.", *id)}})
}

func runRotate(args []string) error {
	fs := support.NewFlagSet("node-delivery rotate")
	logicalID := fs.String("identity", "", "credential logical identity")
	field := fs.String("field", "", "credential field")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*logicalID) == "" || strings.TrimSpace(*field) == "" {
		return fmt.Errorf("node-delivery rotate requires --identity and --field")
	}
	client, err := newBridgeClient()
	if err != nil {
		return err
	}
	response, err := client.Rotate(context.Background(), *logicalID, *field)
	if err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, response, cliapp.MutationReport{Result: []string{fmt.Sprintf("%s:%s rotated to generation %d.", response.GetLogicalId(), response.GetField(), response.GetGeneration())}})
}
