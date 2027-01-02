package prose

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose/prose_v1connect"
	"google.golang.org/protobuf/types/known/structpb"
)

type documentFixtureClient struct {
	connectv1.ProseStudioServiceClient
	listRequest  *v1.ListDocumentsRequest
	getRequest   *v1.GetDocumentRequest
	listResponse *v1.ListDocumentsResponse
	getResponse  *v1.GetDocumentResponse
}

func (f *documentFixtureClient) ListDocuments(_ context.Context, req *connect.Request[v1.ListDocumentsRequest]) (*connect.Response[v1.ListDocumentsResponse], error) {
	f.listRequest = req.Msg
	return connect.NewResponse(f.listResponse), nil
}

func (f *documentFixtureClient) GetDocument(_ context.Context, req *connect.Request[v1.GetDocumentRequest]) (*connect.Response[v1.GetDocumentResponse], error) {
	f.getRequest = req.Msg
	return connect.NewResponse(f.getResponse), nil
}

func documentContext(flags map[string]string, bools map[string]bool) cliapp.RunContext {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "status"}, {Name: "limit"}, {Name: "id"}, {Name: "text-only", Bool: true},
	}}
	return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: schema, Flags: flags, BoolFlags: bools})
}

func TestCLIDocumentCommandsUseTypedFlags(t *testing.T) {
	t.Run("document list and show decode typed flags not raw payloads [REQ:PS-P0-039]", func(t *testing.T) {
		client := &documentFixtureClient{
			listResponse: &v1.ListDocumentsResponse{Documents: []*v1.DocumentSummary{{Id: "doc-1", Title: "One", Status: "assembled"}}},
			getResponse:  &v1.GetDocumentResponse{Document: &v1.Document{Id: "doc-1", Title: "One", Status: "assembled", AssembledText: "Body."}},
		}
		h := &handlers{client: client}
		_, err := h.listDocumentsCall(documentContext(map[string]string{"status": "assembled", "limit": "7"}, nil))
		require.NoError(t, err)
		require.NotNil(t, client.listRequest)
		require.Equal(t, "assembled", client.listRequest.GetStatus())
		require.Equal(t, int32(7), client.listRequest.GetLimit())

		_, err = h.listDocumentsCall(documentContext(map[string]string{"limit": "999"}, nil))
		require.ErrorContains(t, err, "--limit")
		require.Equal(t, int32(7), client.listRequest.GetLimit(), "an invalid flag is refused before the client call")

		_, err = h.getDocumentCall(documentContext(map[string]string{"id": "doc-1"}, nil))
		require.NoError(t, err)
		require.Equal(t, "doc-1", client.getRequest.GetId())
		_, err = h.getDocumentCall(documentContext(map[string]string{}, nil))
		require.ErrorContains(t, err, "--id is required")
	})

	t.Run("manifest declares typed local flags and no raw request payload [REQ:PS-P0-039]", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
		require.NoError(t, err)
		var manifest struct {
			Groups []struct {
				Commands []struct {
					Name  string `json:"name"`
					Flags []struct {
						Name       string `json:"name"`
						LocalOnly  bool   `json:"local_only"`
						BindWaiver string `json:"bind_waiver"`
					} `json:"flags"`
					Binding struct {
						Service string `json:"service"`
						Method  string `json:"method"`
					} `json:"binding"`
				} `json:"commands"`
			} `json:"groups"`
		}
		require.NoError(t, json.Unmarshal(raw, &manifest))
		commands := map[string]struct {
			flags   []string
			method  string
			service string
		}{}
		for _, group := range manifest.Groups {
			for _, command := range group.Commands {
				flags := make([]string, 0, len(command.Flags))
				for _, flag := range command.Flags {
					flags = append(flags, flag.Name)
					if command.Name == "document-list" || command.Name == "document-show" {
						require.True(t, flag.LocalOnly && flag.BindWaiver != "", "%s flag %s must declare local handling", command.Name, flag.Name)
					}
				}
				commands[command.Name] = struct {
					flags   []string
					method  string
					service string
				}{flags: flags, method: command.Binding.Method, service: command.Binding.Service}
			}
		}
		assertTypedDocumentCommand(t, commands["document-list"], "ListDocuments", "limit", "status")
		assertTypedDocumentCommand(t, commands["document-show"], "GetDocument", "id", "text-only")
	})

	t.Run("document reports render for a reader not a serialized message [REQ:PS-P0-039]", func(t *testing.T) {
		coherence, err := structpb.NewStruct(map[string]any{
			"cross_section_repetition": 0.12,
			"style_drift":              0.03,
			"thresholds":               map[string]any{"max_cross_section_repetition": 0.5},
			"verdict":                  map[string]any{"coherent": true},
		})
		require.NoError(t, err)
		doc := &v1.Document{
			Id: "doc-1", Title: "A Reader Document", ProfileKey: "article-profile", Status: "assembled",
			AssembledText: "First paragraph.\n\nSecond paragraph.",
			Outline:       []*v1.OutlineSection{{Intent: "opening", Summary: "Set up", TargetWords: 40}},
			Coherence:     coherence,
			DocumentProvenance: &v1.DocumentProvenance{
				SectionCount: 2, WordCount: 4, TotalCostMicros: 4200,
				Providers: []string{"local-provider"}, Models: []string{"local-model"},
			},
		}
		list := documentListReport(nil, &v1.ListDocumentsResponse{Documents: []*v1.DocumentSummary{{
			Id: "doc-1", Title: "A Reader Document", Status: "assembled", WordCount: 4, SectionCount: 2, TotalCostMicros: 4200, Coherent: true,
		}}})
		require.Contains(t, list.Summary[0], "newest first")
		joinedList := strings.Join(list.Results, "\n")
		require.Contains(t, joinedList, "TITLE")
		require.Contains(t, joinedList, "A Reader Document")
		require.NotContains(t, joinedList, `"documents"`, "the list is a reader table, not protojson")

		show := documentShowReport(documentContext(map[string]string{}, map[string]bool{}), &v1.GetDocumentResponse{Document: doc})
		joinedShow := strings.Join(show.Results, "\n")
		require.Contains(t, joinedShow, "Article")
		require.Contains(t, joinedShow, "First paragraph.")
		require.Contains(t, joinedShow, "Outline")
		require.Contains(t, joinedShow, "Coherence")
		require.Contains(t, joinedShow, "style drift")
		require.Contains(t, strings.Join(show.Summary, "\n"), "local-provider")
		require.NotContains(t, joinedShow, `"assembled_text"`)

		textOnly := documentShowReport(documentContext(map[string]string{}, map[string]bool{"text-only": true}), &v1.GetDocumentResponse{Document: doc})
		require.Equal(t, []string{"First paragraph.\n\nSecond paragraph."}, textOnly.Results)
	})
}

func assertTypedDocumentCommand(t *testing.T, command struct {
	flags   []string
	method  string
	service string
}, method string, wanted ...string) {
	t.Helper()
	require.Equal(t, method, command.method)
	require.Equal(t, "ProseStudioService", command.service)
	require.NotContains(t, command.flags, "request-json", "%s must use typed flags rather than a raw request payload", method)
	for _, flag := range wanted {
		require.Contains(t, command.flags, flag)
	}
}
