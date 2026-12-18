package library

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library/library_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/shared"
)

type pr4LibrarySearchReceipt struct {
	Query        string          `json:"query"`
	TopIDs       []string        `json:"top_ids"`
	ExpectedRank map[string]*int `json:"expected_ranks"`
}

type pr4LibrarySearchReceiptFile struct {
	Results []pr4LibrarySearchReceipt `json:"results"`
}

type pr4QualifiedWorkflow struct {
	ID       string   `json:"id"`
	Query    string   `json:"query"`
	Programs []string `json:"programs"`
	Coverage string   `json:"coverage"`
	Gap      string   `json:"gap"`
}

type pr4DeclaredContract struct {
	Name        string `json:"name"`
	Purpose     string `json:"purpose"`
	OwnerSkill  string `json:"owner_skill"`
	Description string `json:"description"`
	Coverage    string `json:"coverage"`
	Bindings    []struct {
		ID string `json:"id"`
	} `json:"bindings"`
}

type pr4DiscoverySearchServer struct {
	libraryconnect.UnimplementedLibraryServiceHandler
	byQuery map[string][]*sharedv1.LibraryProgram
}

func (s pr4DiscoverySearchServer) ListLibrary(_ context.Context, req *connect.Request[libraryv1.ListLibraryRequest]) (*connect.Response[libraryv1.ListLibraryResponse], error) {
	key := strings.ToLower(strings.TrimSpace(req.Msg.GetQuery()))
	return connect.NewResponse(&libraryv1.ListLibraryResponse{Programs: s.byQuery[key]}), nil
}

func TestPR4Discovery30ExactRoutesRemainSearchableAndPartialsStayPartial(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	readJSON := func(path string, target any) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(repoRoot, path))
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(data, target))
	}
	var baseline pr4LibrarySearchReceiptFile
	readJSON("scenarios/program-runtime/cli/domains/library/testdata/pr4-discovery30-library-search-baseline.json", &baseline)
	var workflows []pr4QualifiedWorkflow
	readJSON("scenarios/prompt-manager/api/internal/projection/testdata/pr4-qualified30-discovery.json", &workflows)
	require.Len(t, baseline.Results, 30)
	require.Len(t, workflows, 30)

	workflowByID := make(map[string]pr4QualifiedWorkflow, len(workflows))
	for _, workflow := range workflows {
		workflowByID[workflow.ID] = workflow
	}
	programByName := make(map[string]*sharedv1.LibraryProgram)
	contractFor := func(name string) *sharedv1.LibraryProgram {
		t.Helper()
		if cached := programByName[name]; cached != nil {
			return cached
		}
		parts := strings.SplitN(name, ".", 2)
		if len(parts) != 2 && strings.HasPrefix(name, "research/") {
			parts = strings.SplitN(name, "/", 2)
		}
		require.Len(t, parts, 2, "contract id %q must be scenario.program or research/program", name)
		contractPath := filepath.Join("scenarios", parts[0], ".vrooli", "program-runtime", parts[1]+".json")
		if _, err := os.Stat(filepath.Join(repoRoot, contractPath)); os.IsNotExist(err) {
			program := &sharedv1.LibraryProgram{Id: name, Name: name, Scenario: parts[0], Kind: "contract", Version: 1, Tier: "promoted", Current: true}
			programByName[name] = program
			return program
		}
		var contract pr4DeclaredContract
		readJSON(contractPath, &contract)
		require.Equal(t, name, contract.Name)
		bindingIDs := make([]string, 0, len(contract.Bindings))
		for _, binding := range contract.Bindings {
			bindingIDs = append(bindingIDs, binding.ID)
		}
		program := &sharedv1.LibraryProgram{
			Id: name, Name: name, Scenario: parts[0], Kind: "contract", Version: 1,
			Tier: "promoted", Current: true, Purpose: contract.Purpose,
			Description: contract.Description, Coverage: contract.Coverage,
			CalledBindingIds: bindingIDs,
		}
		programByName[name] = program
		return program
	}

	byQuery := make(map[string][]*sharedv1.LibraryProgram, 30)
	for _, receipt := range baseline.Results {
		var workflow pr4QualifiedWorkflow
		found := false
		for _, candidate := range workflows {
			if candidate.Query == receipt.Query {
				workflow, found = candidate, true
				break
			}
		}
		require.True(t, found, "baseline query not in frozen cohort: %s", receipt.Query)
		catalog := make([]*sharedv1.LibraryProgram, 0, len(receipt.TopIDs)+len(workflow.Programs))
		seen := make(map[string]bool)
		for _, name := range receipt.TopIDs {
			catalog = append(catalog, contractFor(name))
			seen[name] = true
		}
		if workflow.Coverage == "exact" {
			for _, name := range workflow.Programs {
				if !seen[name] {
					catalog = append(catalog, contractFor(name))
					seen[name] = true
				}
			}
		}
		byQuery[strings.ToLower(receipt.Query)] = catalog
	}

	_, handler := libraryconnect.NewLibraryServiceHandler(pr4DiscoverySearchServer{byQuery: byQuery})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	h := &handlers{client: libraryconnect.NewLibraryServiceClient(server.Client(), server.URL)}
	exactCount := 0
	for _, receipt := range baseline.Results {
		workflow := workflowByIDForQuery(t, workflows, receipt.Query)
		t.Run(workflow.ID, func(t *testing.T) {
			ctx, err := cliapp.NewTestRunContextFromArgs(
				cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "query", Required: true}}, Flags: []cliapp.Flag{{Name: "kind"}, {Name: "limit"}}},
				[]string{receipt.Query, "--kind", "contract", "--limit", "20"}, nil, nil, nil,
			)
			require.NoError(t, err)
			got, err := h.list(ctx)
			require.NoError(t, err)
			if workflow.Coverage == "exact" {
				exactCount++
				for _, expected := range workflow.Programs {
					found := false
					for _, program := range got.GetPrograms() {
						found = found || program.GetName() == expected
					}
					require.True(t, found, "exact contract %s was not returned in top 20 for neutral query %q", expected, receipt.Query)
				}
			} else {
				require.Equal(t, "partial", workflow.Coverage)
				require.NotEmpty(t, strings.TrimSpace(workflow.Gap), "partial row must preserve its unsupported step")
			}
		})
	}
	require.Equal(t, 12, exactCount)
	require.Equal(t, "partial", workflowByID["WF-92455EF5"].Coverage, "raw test logs remain a partial workflow")
	require.Equal(t, "partial", workflowByID["WF-AE8EA03F"].Coverage, "run status and raw logs remain unsupported")
}

func workflowByIDForQuery(t *testing.T, workflows []pr4QualifiedWorkflow, query string) pr4QualifiedWorkflow {
	t.Helper()
	for _, workflow := range workflows {
		if workflow.Query == query {
			return workflow
		}
	}
	t.Fatalf("query absent from frozen cohort: %q", query)
	return pr4QualifiedWorkflow{}
}
