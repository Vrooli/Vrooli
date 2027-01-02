package discovery

import (
	"fmt"
	"sort"
	"strings"
)

// identicalPackageStructShapes proposes one-owner review candidates for exact
// duplicate named struct shapes. It stays within a Go package and requires an
// anonymous struct expression with fields, avoiding primitive aliases and
// cross-package wire types. Equal shape does not establish equal semantics.
func identicalPackageStructShapes(symbols []symbol) []Opportunity {
	groups := map[string][]symbol{}
	for _, candidate := range symbols {
		shape := strings.TrimSpace(candidate.typeExpression)
		if candidate.language != "go" || candidate.pkg == "" || candidate.name == "" || candidate.start <= 0 ||
			candidate.end < candidate.start || !strings.HasPrefix(shape, "struct {") || !strings.Contains(shape, "\n") {
			continue
		}
		groups[candidate.pkg+"\x00"+shape] = append(groups[candidate.pkg+"\x00"+shape], candidate)
	}

	var result []Opportunity
	for _, members := range groups {
		if len(members) < 2 {
			continue
		}
		sort.Slice(members, func(i, j int) bool {
			if members[i].path != members[j].path {
				return members[i].path < members[j].path
			}
			return members[i].start < members[j].start
		})
		opportunity := Opportunity{
			Title:            fmt.Sprintf("Review %d identical same-package struct declarations", len(members)),
			Reason:           "These named Go structs in one package have the same normalized field shape. A shared owner may remove repeated declarations, but equal fields do not prove equal serialization or domain obligations.",
			Action:           "Compare callers, JSON/protobuf contracts and lifecycle ownership. Choose one canonical type only when obligations match; migrate callers, preserve endpoint-specific behavior, and run the owning package tests.",
			ReplacementLines: len(members) - 1,
		}
		for i, member := range members {
			opportunity.Locations = append(opportunity.Locations, location(member))
			if i > 0 {
				opportunity.RemovableLines += member.end - member.start + 1
			}
		}
		result = append(result, opportunity)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Locations[0].Path != result[j].Locations[0].Path {
			return result[i].Locations[0].Path < result[j].Locations[0].Path
		}
		return result[i].Locations[0].StartLine < result[j].Locations[0].StartLine
	})
	return result
}
