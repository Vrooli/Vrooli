package resourcecli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/commandtree"
)

type BahmniLiteCommandID string

const (
	BahmniLiteInstall     BahmniLiteCommandID = "install"
	BahmniLiteStart       BahmniLiteCommandID = "start"
	BahmniLiteStop        BahmniLiteCommandID = "stop"
	BahmniLiteStatus      BahmniLiteCommandID = "status"
	BahmniLiteHealth      BahmniLiteCommandID = "health"
	BahmniLiteLogs        BahmniLiteCommandID = "logs"
	BahmniLiteRemove      BahmniLiteCommandID = "remove"
	BahmniLiteCredentials BahmniLiteCommandID = "credentials"
)

type BahmniLiteRequest struct {
	InstanceID, Service string
	Tail                int
	JSON                bool
}

func BahmniLiteCommandSpecs() []commandtree.Spec[BahmniLiteCommandID] {
	instance := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic evaluation instance identifier"}, commandtree.JSONOption()}}
	logs := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic evaluation instance identifier"}, {Name: "--service", ValueName: "service", Description: "Optional owned Compose service name"}, {Name: "--tail", ValueName: "count", Description: "Maximum recent log lines (1–500)"}, commandtree.JSONOption()}}
	return []commandtree.Spec[BahmniLiteCommandID]{
		{Name: string(BahmniLiteInstall), Summary: "Acquire the digest-pinned Bahmni Lite images", Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}}, Handler: BahmniLiteInstall},
		{Name: string(BahmniLiteStart), Summary: "Start one isolated synthetic Bahmni Lite instance", Args: instance, Handler: BahmniLiteStart},
		{Name: string(BahmniLiteStop), Summary: "Stop only the verified containers for one instance", Args: instance, Handler: BahmniLiteStop},
		{Name: string(BahmniLiteStatus), Summary: "Show instance status and internal URL", Args: instance, Handler: BahmniLiteStatus},
		{Name: string(BahmniLiteHealth), Summary: "Check Bahmni Lite web readiness", Args: instance, Handler: BahmniLiteHealth},
		{Name: string(BahmniLiteLogs), Summary: "Read bounded owner-verified Compose logs", Args: logs, Handler: BahmniLiteLogs},
		{Name: string(BahmniLiteRemove), Summary: "Remove one owned instance and its named volumes", Args: instance, Handler: BahmniLiteRemove},
		{Name: string(BahmniLiteCredentials), Summary: "Read the private synthetic evaluation credentials", Args: instance, Handler: BahmniLiteCredentials},
	}
}
func ParseBahmniLiteRequest(action BahmniLiteCommandID, args []string) (BahmniLiteRequest, error) {
	var spec *commandtree.Spec[BahmniLiteCommandID]
	for _, item := range BahmniLiteCommandSpecs() {
		if item.Handler == action {
			x := item
			spec = &x
			break
		}
	}
	if spec == nil {
		return BahmniLiteRequest{}, fmt.Errorf("unknown Bahmni Lite operation %q", action)
	}
	p, err := commandtree.ParseArgs("resource bahmni-lite "+string(action), "", spec.Args, args)
	if err != nil {
		return BahmniLiteRequest{}, err
	}
	r := BahmniLiteRequest{InstanceID: strings.TrimSpace(p.FlagValue("--instance-id")), Service: strings.TrimSpace(p.FlagValue("--service")), JSON: p.HasFlag("--json")}
	if action != BahmniLiteInstall && r.InstanceID == "" {
		return BahmniLiteRequest{}, fmt.Errorf("--instance-id is required")
	}
	if action == BahmniLiteLogs {
		r.Tail, err = strconv.Atoi(strings.TrimSpace(p.FlagValue("--tail")))
		if err != nil {
			r.Tail = 100
		}
		if r.Tail < 1 || r.Tail > 500 {
			return BahmniLiteRequest{}, fmt.Errorf("--tail must be from 1 to 500")
		}
	}
	return r, nil
}
