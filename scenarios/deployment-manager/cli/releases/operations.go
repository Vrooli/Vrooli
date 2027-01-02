package releases

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/cli-core/operationstanding"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

func (c *Commands) operation(in input) (*pb.GetReleaseOperationResponse, error) {
	r, err := call(c.operationClient.GetOperation, &pb.GetReleaseOperationRequest{OperationId: in.Positional("operation_id")})
	if err == nil && r.Operation == nil {
		return nil, errors.New("missing operation")
	}
	return r, err
}
func renderProtoOperationResult(operation *pb.ReleaseOperation) error {
	status := strings.ToLower(strings.TrimPrefix(operation.GetStatus().String(), "RELEASE_OPERATION_STATUS_"))
	fallbackID := operation.GetOperationId()
	fmt.Fprintf(os.Stdout, "Release operation %s status: %s\n", fallbackID, status)
	if operation.GetReleaseId() != "" {
		fmt.Fprintf(os.Stdout, "  release: %s\n", operation.GetReleaseId())
	}
	if operation.GetError() != "" {
		fmt.Fprintf(os.Stdout, "  error: %s\n", operation.GetError())
	}
	standing := releaseOperationStanding{
		lifecycle: status,
		phase:     operation.GetActiveStage(),
		reattach:  fmt.Sprintf("deployment-manager releases operation %s", fallbackID),
		directive: releaseOperationDirective(status),
	}
	if operation.GetReleaseId() != "" {
		fmt.Fprintf(os.Stdout, "  inspect release: deployment-manager releases get %s\n", operation.GetReleaseId())
	}
	return operationstanding.WriteText(os.Stdout, standing)
}

func renderOperationResult(body []byte) error {
	var operation struct {
		OperationID string `json:"operation_id"`
		ReleaseID   string `json:"release_id"`
		Status      string `json:"status"`
		ActiveStage string `json:"active_stage"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &operation); err != nil || operation.OperationID == "" {
		fmt.Println(string(body))
		return nil
	}
	fmt.Fprintf(os.Stdout, "Release operation %s status: %s\n", operation.OperationID, operation.Status)
	if operation.ReleaseID != "" {
		fmt.Fprintf(os.Stdout, "  release: %s\n", operation.ReleaseID)
	}
	if operation.Error != "" {
		fmt.Fprintf(os.Stdout, "  error: %s\n", operation.Error)
	}
	standing := releaseOperationStanding{
		lifecycle: operation.Status,
		phase:     operation.ActiveStage,
		reattach:  fmt.Sprintf("deployment-manager releases operation %s", operation.OperationID),
		directive: releaseOperationDirective(operation.Status),
	}
	if operation.ReleaseID != "" {
		fmt.Fprintf(os.Stdout, "  inspect release: deployment-manager releases get %s\n", operation.ReleaseID)
	}
	return operationstanding.WriteText(os.Stdout, standing)
}

type releaseOperationStanding struct {
	lifecycle string
	phase     string
	directive string
	reattach  string
}

func (s releaseOperationStanding) GetLifecycle() string                { return s.lifecycle }
func (s releaseOperationStanding) GetActivePhase() string              { return s.phase }
func (s releaseOperationStanding) GetEtaKnown() bool                   { return false }
func (s releaseOperationStanding) GetEstimatedRemainingSeconds() int32 { return 0 }
func (s releaseOperationStanding) GetDirective() string                { return s.directive }
func (s releaseOperationStanding) GetReattachCommand() string          { return s.reattach }

func releaseOperationDirective(status string) string {
	switch status {
	case "queued", "running":
		return "wait"
	case "ambiguous":
		return "reconcile"
	case "failed", "canceled":
		return "inspect"
	case "complete":
		return "inspect"
	default:
		return "inspect"
	}
}
