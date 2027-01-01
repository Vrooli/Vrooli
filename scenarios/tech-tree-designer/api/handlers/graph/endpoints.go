package graph

import (
	"tech-tree-designer/internal/module"

	graphconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph/graph_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "graph-systems",
		Path:        graphconnect.GraphServiceListSystemsProcedure,
		Method:      "POST",
		Summary:     "List repository systems and observed imports",
		Description: "Join repository declarations to the current import scan with provenance, revisions and coverage gaps.",
		Category:    "graph",
		Request:     &module.Schema{Type: "ListSystemsRequest"},
		Response:    &module.Schema{Type: "ListSystemsResponse"},
	},
	{
		ID:          "graph-describe",
		Path:        graphconnect.GraphServiceDescribeTechTreeProcedure,
		Method:      "POST",
		Summary:     "Describe the scenario interface graph",
		Description: "Returns live scenario nodes and proto-import edges from the configured graph source.",
		Category:    "graph",
		Request:     &module.Schema{Type: "DescribeTechTreeRequest"},
		Response:    &module.Schema{Type: "DescribeTechTreeResponse"},
	},
	{
		ID:          "graph-neighborhood",
		Path:        graphconnect.GraphServiceGetNeighborhoodProcedure,
		Method:      "POST",
		Summary:     "Get a graph neighborhood",
		Description: "Returns the nodes and edges within a local directed or incoming radius around one scenario.",
		Category:    "graph",
		Request:     &module.Schema{Type: "GetNeighborhoodRequest"},
		Response:    &module.Schema{Type: "DescribeTechTreeResponse"},
	},
	{
		ID:          "graph-path",
		Path:        graphconnect.GraphServiceFindPathProcedure,
		Method:      "POST",
		Summary:     "Find a graph path",
		Description: "Returns the shortest directed path between two scenarios when an interface-dependency path exists.",
		Category:    "graph",
		Request:     &module.Schema{Type: "FindPathRequest"},
		Response:    &module.Schema{Type: "DescribeTechTreeResponse"},
	},
	{
		ID:          "graph-ancestors",
		Path:        graphconnect.GraphServiceListAncestorsProcedure,
		Method:      "POST",
		Summary:     "List graph ancestors",
		Description: "Returns the dependency ancestors reachable from a scenario through proto-import edges.",
		Category:    "graph",
		Request:     &module.Schema{Type: "ListAncestorsRequest"},
		Response:    &module.Schema{Type: "DescribeTechTreeResponse"},
	},
	{
		ID:          "graph-export",
		Path:        graphconnect.GraphServiceExportTechTreeProcedure,
		Method:      "POST",
		Summary:     "Export the graph",
		Description: "Exports the scenario interface graph as DOT, JSON, or plain text.",
		Category:    "graph",
		Request:     &module.Schema{Type: "ExportTechTreeRequest"},
		Response:    &module.Schema{Type: "ExportTechTreeResponse"},
	},
}
