package prose

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
	prosev1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
)

type reqsessionCLICommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Binding     struct {
		Kind   string `json:"kind"`
		Method string `json:"method"`
	} `json:"binding"`
	Governance struct {
		Effect      string   `json:"effect"`
		RunEligible bool     `json:"run_eligible"`
		Permissions []string `json:"permissions"`
	} `json:"governance"`
	Architecture struct {
		Primitive string `json:"primitive"`
	} `json:"architecture"`
}

type reqsessionWidget struct {
	id          string
	component   string
	slot        string
	scope       string
	description string
	props       string
}

var (
	reqsessionWidgetID   = regexp.MustCompile(`@vrooliWidget\s+(\S+)`)
	reqsessionWidgetRest = map[string]*regexp.Regexp{
		"export":      regexp.MustCompile(`@vrooliWidgetExport\s+(\S+)`),
		"slot":        regexp.MustCompile(`@vrooliWidgetSlot\s+(\S+)`),
		"scope":       regexp.MustCompile(`@vrooliWidgetScope\s+(\S+)`),
		"description": regexp.MustCompile(`@vrooliWidgetDescription\s+([^\r\n*]+)`),
		"props":       regexp.MustCompile(`@vrooliWidgetProps\s+(\{.*?\})`),
	}
	reqsessionWidgetIDPattern = regexp.MustCompile(`^prose-studio-[a-z0-9-]+$`)
)

func TestProgrammaticSurface(t *testing.T) {
	t.Run("exposes Connect-RPC with CLI verb parity JSON output and governed widget declarations [REQ:PS-P0-028]", func(t *testing.T) {
		root, err := filepath.Abs("../../..")
		require.NoError(t, err)
		reqsessionVerifyConnectCLIParity(t, root)
		reqsessionVerifyWidgetDeclarations(t, root)
	})
}

func reqsessionVerifyConnectCLIParity(t *testing.T, root string) {
	t.Helper()
	service := prosev1.File_prose_studio_v1_prose_prose_proto.Services().ByName("ProseStudioService")
	require.NotNil(t, service)
	methods := service.Methods()
	require.GreaterOrEqual(t, methods.Len(), 19)

	var manifest struct {
		Groups []struct {
			Name     string                 `json:"name"`
			Commands []reqsessionCLICommand `json:"commands"`
		} `json:"groups"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "cli", "manifest.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &manifest))
	commands := map[string]reqsessionCLICommand{}
	for _, group := range manifest.Groups {
		if group.Name != "prose" {
			continue
		}
		for _, command := range group.Commands {
			commands[command.Binding.Method] = command
		}
	}
	evidence := reqsessionEvidenceByPath(t, root)
	endpoints := reqsessionEndpointPaths(t, root)
	register, err := os.ReadFile(filepath.Join(root, "cli", "domains", "prose", "register.go"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, strings.Count(string(register), "cliapp.ProtoList("), methods.Len())

	for i := 0; i < methods.Len(); i++ {
		method := methods.Get(i).Name()
		command, ok := commands[string(method)]
		require.True(t, ok, "RPC %s has no CLI verb", method)
		require.Equal(t, "connect-rpc", command.Binding.Kind)
		require.Contains(t, []string{"read", "write"}, command.Governance.Effect)
		require.True(t, command.Governance.RunEligible)
		require.NotEmpty(t, command.Governance.Permissions)
		require.Equal(t, "proto_list", command.Architecture.Primitive)
		path := "prose " + command.Name
		require.Equal(t, "proto_list", evidence[path], "CLI verb %s must emit JSON through the verified primitive", path)
		require.Contains(t, command.Description, "")
		rpcPath := "/" + string(service.FullName()) + "/" + string(method)
		require.True(t, endpoints[rpcPath], "Connect-RPC endpoint %s must be declared", rpcPath)
	}
}

func reqsessionEvidenceByPath(t *testing.T, root string) map[string]string {
	t.Helper()
	var artifact struct {
		Commands []struct {
			Path              string `json:"path"`
			Binding           string `json:"binding"`
			ObservedPrimitive string `json:"observed_primitive"`
		} `json:"commands"`
	}
	raw, err := os.ReadFile(filepath.Join(root, ".vrooli", "generated", "cli-primitive-evidence.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &artifact))
	out := map[string]string{}
	for _, command := range artifact.Commands {
		require.Equal(t, command.Binding, reqsessionBindingServiceMethod(command.Binding))
		out[command.Path] = command.ObservedPrimitive
	}
	return out
}

func reqsessionBindingServiceMethod(binding string) string {
	if strings.Count(binding, ".") != 2 {
		return binding
	}
	parts := strings.SplitN(binding, ".", 2)
	return parts[1]
}

func reqsessionEndpointPaths(t *testing.T, root string) map[string]bool {
	t.Helper()
	var document struct {
		Endpoints []struct {
			Path   string `json:"path"`
			Method string `json:"method"`
		} `json:"endpoints"`
	}
	raw, err := os.ReadFile(filepath.Join(root, ".vrooli", "endpoints.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &document))
	out := map[string]bool{}
	for _, endpoint := range document.Endpoints {
		if endpoint.Method == "POST" {
			out[endpoint.Path] = true
		}
	}
	return out
}

func reqsessionVerifyWidgetDeclarations(t *testing.T, root string) {
	t.Helper()
	widgets := map[string]reqsessionWidget{}
	uiRoot := filepath.Join(root, "ui", "src")
	err := filepath.WalkDir(uiRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".tsx") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		widget, ok := reqsessionParseWidget(raw)
		require.True(t, ok || !strings.Contains(string(raw), "@vrooliWidget"), path)
		if ok {
			widgets[widget.id] = widget
			require.Contains(t, string(raw), "export function "+widget.component, path)
		}
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, widgets, "at least one Prose Studio widget must be declared for discovery")
	for id, widget := range widgets {
		require.True(t, reqsessionWidgetIDPattern.MatchString(id), id)
		require.NotEmpty(t, widget.component)
		require.Contains(t, []string{"inline", "sidebar", "full"}, widget.slot)
		require.Contains(t, []string{"scenario", "global"}, widget.scope)
		require.NotEmpty(t, widget.description)
		var schema map[string]any
		require.NoError(t, json.Unmarshal([]byte(widget.props), &schema), "widget %s props must be valid JSON", id)
		require.NotEmpty(t, schema)
	}
}

func reqsessionParseWidget(raw []byte) (reqsessionWidget, bool) {
	match := reqsessionWidgetID.FindSubmatch(raw)
	if match == nil {
		return reqsessionWidget{}, false
	}
	widget := reqsessionWidget{id: string(match[1])}
	widget.component = reqsessionWidgetField(raw, "export")
	widget.slot = strings.ToLower(reqsessionWidgetField(raw, "slot"))
	widget.scope = strings.ToLower(reqsessionWidgetField(raw, "scope"))
	widget.description = strings.TrimSpace(reqsessionWidgetField(raw, "description"))
	widget.props = reqsessionWidgetField(raw, "props")
	return widget, true
}

func reqsessionWidgetField(raw []byte, name string) string {
	pattern := reqsessionWidgetRest[name]
	if pattern == nil {
		return ""
	}
	match := pattern.FindSubmatch(raw)
	if match == nil {
		return ""
	}
	return string(match[1])
}

func TestOperatorSurfaces(t *testing.T) {
	t.Run("partially covers backend support for set diversity basis emission order and none-of-these reroll with negative conditioning [REQ:PS-P0-029]", func(t *testing.T) {
		root, err := filepath.Abs("../../..")
		require.NoError(t, err)
		for _, page := range []string{"variation-board", "style-library", "document-workspace", "declaration-registry"} {
			raw, err := os.ReadFile(filepath.Join(root, "experience", "pages", page+".json"))
			require.NoError(t, err, page)
			require.Contains(t, string(raw), `"states"`, page)
			if page == "variation-board" {
				require.Contains(t, string(raw), "OT-P0-029", page)
			}
		}
		texts, ordinals, err := decodeCandidates(GatewayRequest{Strategy: samplerDirect, K: 2}, `["First candidate","Second candidate"]`)
		require.NoError(t, err)
		require.Equal(t, []string{"First candidate", "Second candidate"}, texts)
		require.Equal(t, []int{0, 0}, ordinals)

		// Behavioral backend support for the variation board: candidates stay in
		// gateway emission order, set diversity is one measured number with its
		// basis named, and rejecting every candidate (none of these) rerolls the
		// unpinned set under negative conditioning.
		firstSet := []string{"A precise opening about river erosion.", "An unrelated meditation on brass instruments."}
		secondSet := []string{"A third opening about mountain weather.", "A fourth opening about library silence."}
		gw := &reqsessionGateway{factory: func(req GatewayRequest, call int) []GatewayCandidate {
			source := secondSet
			if call == 1 {
				source = firstSet
			}
			out := make([]GatewayCandidate, req.K)
			for i := 0; i < req.K; i++ {
				out[i] = reqsessionCandidate(source[i], req.MaxOutputTokens, "profile")
			}
			return out
		}}
		s := newReqsessionService(t, gw)
		ctx := context.Background()
		_, err = s.CreateProfile(ctx, Profile{
			Key: "operator-surface-profile", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2}, Budget: Budget{MaxOutputTokens: 128},
		})
		require.NoError(t, err)
		first, err := s.Generate(ctx, GenerateRequest{ProfileKey: "operator-surface-profile", Query: "write an opening", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, first.Candidates, 2)
		require.Equal(t, firstSet[0], first.Candidates[0].Text)
		require.Equal(t, firstSet[1], first.Candidates[1].Text)
		require.Equal(t, 0, first.Candidates[0].SetIndex)
		require.Equal(t, 1, first.Candidates[1].SetIndex)

		require.NotEmpty(t, first.Round.MeasurementBasis)
		require.Contains(t, first.Round.MeasurementBasis, "lexical")
		rawLexical, err := json.Marshal(first.Round.LexicalSetMeasurements)
		require.NoError(t, err)
		var lexicalSet textmetrics.SetMetrics
		require.NoError(t, json.Unmarshal(rawLexical, &lexicalSet))
		require.True(t, lexicalSet.DiversityAvailable)
		require.Equal(t, 2, lexicalSet.CandidateCount)
		require.Equal(t, 1, lexicalSet.PairCount)
		require.Equal(t, first.Round.MeasurementBasis, lexicalSet.Basis)
		for _, candidate := range first.Candidates {
			rawSet, err := json.Marshal(candidate.SetMeasurements)
			require.NoError(t, err)
			var candidateSet textmetrics.SetMetrics
			require.NoError(t, json.Unmarshal(rawSet, &candidateSet))
			require.Equal(t, lexicalSet, candidateSet, "every card carries the same set-level diversity measurement and basis")
		}

		for _, candidate := range first.Candidates {
			_, err = s.SessionAction(ctx, "reject", first.Session.ID, candidate.ID)
			require.NoError(t, err)
		}
		originalRound := reqsessionPayload(t, s, "prose_rounds", first.Round.ID)
		rerolled, err := s.Reroll(ctx, first.Session.ID, true)
		require.NoError(t, err)
		require.NotEqual(t, first.Round.ID, rerolled.Round.ID)
		require.Equal(t, first.Session.ID, rerolled.Session.ID)
		require.Len(t, gw.calls, 2)
		require.Equal(t, 2, gw.calls[1].K, "none-of-these leaves every slot unpinned and rerolls the whole set")
		require.Equal(t, firstSet, gw.calls[1].Negative.Rejected)
		require.Equal(t, firstSet, rerolled.Round.NegativeContext.Rejected)
		require.Equal(t, secondSet, []string{rerolled.Candidates[0].Text, rerolled.Candidates[1].Text})
		require.Equal(t, originalRound, reqsessionPayload(t, s, "prose_rounds", first.Round.ID), "reroll keeps prior rounds append-only")
	})
}
