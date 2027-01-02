package content

import (
	"fmt"
	"github.com/vrooli/cli-core/cliapp"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	group, err := cliapp.LoadFromManifestPrimitives(manifest, "content", map[string]cliapp.PrimitiveHandler{
		"ContentAccessService.IngestOwned":  cliapp.ProtoMutation(h.ingest, h.ingestReport),
		"ContentAccessService.DelegateRead": cliapp.ProtoMutation(h.delegate, h.delegateReport),
		"ContentAccessService.RevokeRead":   cliapp.ProtoMutation(h.revoke, h.revokeReport),
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("content: load manifest: %w", err)
	}
	return group, nil
}
