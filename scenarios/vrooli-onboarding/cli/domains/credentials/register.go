// Package credentials keeps a key from ever being typed as an argument or shown in an answer.
package credentials

import (
	"fmt"
	"io"
	"os"
	"strings"

	"vrooli-onboarding/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	credentialsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials/credentialsv1connect"
)

// ManifestHandlers binds the command that reads a key from standard input. None
// shows one: a terminal keeps what it shows.
func ManifestHandlers(core *cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"CredentialsService.ProvisionCredential": cliapp.ExternalDelegation(func(ctx cliapp.RunContext) error {
			response, err := provisionCredential(ctx.Core(), ctx.Flag("logical-id"), ctx.Flag("field"), os.Stdin)
			if err != nil {
				return err
			}
			return renderProvision(ctx.Stdout(), ctx.JSON(), response)
		}),
	}
}

func provisionCredential(core *cliapp.ScenarioApp, logicalID, field string, input io.Reader) (*credentialsv1.ProvisionCredentialResponse, error) {
	logicalID = strings.TrimSpace(logicalID)
	if logicalID == "" {
		return nil, fmt.Errorf("--logical-id is required")
	}
	field = strings.TrimSpace(field)
	if field == "" {
		field = "value"
	}
	value, err := io.ReadAll(input)
	if err != nil {
		return nil, fmt.Errorf("read credential from standard input: %w", err)
	}
	valueText := strings.TrimSpace(string(value))
	if valueText == "" {
		return nil, fmt.Errorf("standard input did not contain a credential value")
	}
	response := &credentialsv1.ProvisionCredentialResponse{}
	request := &credentialsv1.ProvisionCredentialRequest{Target: "local", LogicalId: logicalID, Field: field, Value: valueText}
	if err := support.RequestProto(core, credentialsconnect.CredentialsServiceProvisionCredentialProcedure, request, response, "credential"); err != nil {
		return nil, err
	}
	return response, nil
}

func renderProvision(output io.Writer, jsonOutput bool, response *credentialsv1.ProvisionCredentialResponse) error {
	if jsonOutput {
		return support.PrintProto(output, response, "credential")
	}
	return cliapp.RenderMutationReport(output, cliapp.MutationReport{Result: []string{"Credential provisioned"}, NextCommand: []string{support.CLIName + " readiness"}})
}
