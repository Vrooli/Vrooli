package preview

import (
	"encoding/json"
	"fmt"
	"strings"

	"react-component-library/internal/components"
	internalpreview "react-component-library/internal/preview"
)

func jsString(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			sb.WriteString(`\\`)
		case '"':
			sb.WriteString(`\"`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		default:
			if r < 0x20 || r == '<' || r == '>' || r == '&' {
				fmt.Fprintf(&sb, `\u%04x`, r)
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

func jsonObjectLiteral(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "{}"
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return "{}"
	}
	normalized, err := json.Marshal(obj)
	if err != nil {
		return "{}"
	}
	return string(normalized)
}

func compositionJSON(composition *components.StoryComposition) string {
	if composition == nil {
		return "null"
	}
	raw, err := json.Marshal(composition)
	if err != nil {
		return "null"
	}
	return string(raw)
}

func fixtureJSON(fixture *components.StoryFixtureRef, base string) string {
	baseLiteral := jsonObjectLiteral(base)
	if fixture == nil {
		return baseLiteral
	}
	raw, err := json.Marshal(fixture)
	if err != nil {
		return baseLiteral
	}
	payload, payloadErr := internalpreview.ResolveDeterministicFixture(fixture.Asset, fixture.Version, fixture.State)
	if payloadErr != nil {
		failure, _ := json.Marshal(map[string]string{"fixtureError": payloadErr.Error()})
		return "Object.assign(" + baseLiteral + "," + string(raw) + "," + string(failure) + ")"
	}
	payloadJSON, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		return "Object.assign(" + baseLiteral + "," + string(raw) + ")"
	}
	return "Object.assign(" + baseLiteral + "," + string(raw) + "," + string(payloadJSON) + ")"
}

func geometryJSON(geometry *components.StoryGeometry) string {
	if geometry == nil {
		return "null"
	}
	raw, err := json.Marshal(geometry)
	if err != nil {
		return "null"
	}
	return string(raw)
}

func jsonArrayLiteral(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "[]"
	}
	var arr []any
	if err := json.Unmarshal([]byte(raw), &arr); err != nil {
		return "[]"
	}
	normalized, err := json.Marshal(arr)
	if err != nil {
		return "[]"
	}
	return string(normalized)
}

// hostJSON is the story's declared required host as a JS literal, or null.
func hostJSON(host *components.StoryHost) string {
	if host == nil || strings.TrimSpace(host.Element) == "" {
		return "null"
	}
	return "{\"element\":" + jsString(strings.TrimSpace(host.Element)) + "}"
}

// aliasProbeStory is the story that tries the contract's option aliases: the
// first anatomy story (the story with every prop at its default), else the
// first story. One story carries them so the claims are tried once per run.
func aliasProbeStory(contract *components.StoryContract) string {
	for _, definition := range contract.Stories {
		if definition.Role == "anatomy" {
			return definition.ID
		}
	}
	if len(contract.Stories) > 0 {
		return contract.Stories[0].ID
	}
	return ""
}

// aliasClaimsJSON is the option aliases the harness tries on storyID: prop,
// aliased options and the option they claim to draw as. "[]" when storyID is
// not the probe story or the contract declares none.
func aliasClaimsJSON(contract *components.StoryContract, storyID string) string {
	if contract == nil || len(contract.Aliases) == 0 || aliasProbeStory(contract) != storyID {
		return "[]"
	}
	type claim struct {
		Prop    string   `json:"prop"`
		Options []string `json:"options"`
		SameAs  string   `json:"sameAs"`
	}
	claims := make([]claim, 0, len(contract.Aliases))
	for _, alias := range contract.Aliases {
		claims = append(claims, claim{Prop: alias.Prop, Options: alias.Options, SameAs: alias.SameAs})
	}
	encoded, err := json.Marshal(claims)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}
