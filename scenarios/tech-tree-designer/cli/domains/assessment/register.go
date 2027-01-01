// Package assessment prints the same verdict and scope the operator sees.
package assessment

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment/assessment_v1connect"
	"google.golang.org/protobuf/proto"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	return cliapp.LoadProtoGroupFromManifest(core, rpc.AssessmentServiceName, manifest, "assess", cliapp.ProtoBindingOptions{Render: map[string]cliapp.Renderer{"AssessmentService.AssessRelease": render}})
}
func render(ctx cliapp.RunContext, msg proto.Message) error {
	if ctx.JSON() {
		return cliapp.PrintProtoJSON(ctx.Stdout(), msg)
	}
	r, ok := msg.(*pb.AssessReleaseResponse)
	if !ok {
		return fmt.Errorf("unexpected assessment %T", msg)
	}
	result := cliapp.ListReport{Summary: []string{r.Subject, r.Producer + " · " + r.Operation, r.Outcome + " · " + r.Coverage + " coverage"}, ResultsHeading: "Required readers", RetrievalHints: append([]string{r.Next}, r.Limitations...)}
	for _, v := range r.Readers {
		result.Results = append(result.Results, fmt.Sprintf("%s · %s · %s (%d considered, %d excluded)", v.Reader.Owner, v.Reader.Operation, v.State, len(v.Considered), len(v.Excluded)))
	}
	return cliapp.RenderProtoList(ctx, msg, result)
}
