package componenttests_test

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"

	"react-component-library/handlers/components"
	componenttests "react-component-library/handlers/componenttests"
	internalcomponents "react-component-library/internal/components"
	domain "react-component-library/internal/componenttests"
	localdb "react-component-library/internal/database"

	componentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components/components_v1connect"
	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
	testsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests/componenttests_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type failingStoryExecutor struct{}

func (failingStoryExecutor) ExecuteStory(context.Context, string, string, string) (domain.StoryExecution, error) {
	return domain.StoryExecution{Passed: false, Failures: []string{"expected role button, found none"}}, nil
}

func proverFixture(t *testing.T, executor domain.StoryExecutor) (*componenttests.VersionProver, string) {
	t.Helper()
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "catalog", "assets"), 0o755))
	sourceRoot := filepath.Join(root, "library")
	versions := filepath.Join(sourceRoot, "components", "Button", "versions")
	for _, version := range []string{"1.0.0", "1.0.1-draft.1"} {
		dir := filepath.Join(versions, version)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Button.tsx"), []byte("/**\n * @libraryId rcl:Button\n * @version "+version+"\n */\nexport const Button = () => null;"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "story.json"), []byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[{"id":"idle","name":"Idle","args":{},"expect":[{"kind":"role","role":"button","name":"Button"}]}]}`), 0o644))
	}
	require.NoError(t, os.WriteFile(filepath.Join(sourceRoot, "components", "Button", "component.json"), []byte(`{"libraryId":"rcl:Button","catalogId":"controls.button","displayName":"Button","latest":"1.0.0"}`), 0o644))
	assets, repo := components.BuildService(database, schedule.System(), sourceRoot)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, sourceRoot, log.New(io.Discard, "", 0)).Mount(router)
	index := call(router, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, index.Code, index.Body.String())
	return componenttests.NewVersionProverWithExecutor(database, assets, sourceRoot, executor), sourceRoot
}

// The proof is the persisted component-test report's verdict, and a version
// the executor passes is proven once: asking again reuses the current report.
func TestVersionProverProvesAPassingVersionAndReusesItsReport(t *testing.T) {
	prover, _ := proverFixture(t, passingExecutor{})
	proof, err := prover.ProveVersion(context.Background(), "rcl:Button", "1.0.0")
	require.NoError(t, err)
	require.True(t, proof.Passed, "failures: %v", proof.Failures)
	require.False(t, proof.Reused)
	require.NotEmpty(t, proof.ReportID)

	again, err := prover.ProveVersion(context.Background(), "rcl:Button", "1.0.0")
	require.NoError(t, err)
	require.True(t, again.Reused)
	require.Equal(t, proof.ReportID, again.ReportID)
}

func TestVersionProverRejectsDraftEditsAfterBrowserProof(t *testing.T) {
	ctx := context.Background()
	prover, root := proverFixture(t, passingExecutor{})
	version := "1.0.1-draft.1"
	proof, err := prover.ProveVersion(ctx, "rcl:Button", version)
	require.NoError(t, err)
	require.True(t, proof.Passed, "failures: %v", proof.Failures)
	require.NoError(t, proof.VerifyCurrent(ctx))
	path := filepath.Join(root, "components", "Button", "versions", version, "Button.tsx")
	source, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(source, []byte("\n// changed after proof\n")...), 0o644))
	require.ErrorContains(t, proof.VerifyCurrent(ctx), "changed before publication")
}

func TestVersionProverNamesTheFailingResultsOfADraft(t *testing.T) {
	prover, _ := proverFixture(t, failingStoryExecutor{})
	proof, err := prover.ProveVersion(context.Background(), "rcl:Button", "1.0.1-draft.1")
	require.NoError(t, err)
	require.False(t, proof.Passed)
	require.NotEmpty(t, proof.Failures)
	require.Contains(t, proof.Failures[0], "expected role button, found none")
}

// The queue RPC reads the process's shared queue and marks the caller's own
// entry, resolving the component the way RunComponentTest does.
func TestGetComponentTestQueueMarksTheCallersOwnRun(t *testing.T) {
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	sourceRoot := filepath.Join(root, "library")
	require.NoError(t, os.MkdirAll(filepath.Join(sourceRoot, "components", "Button", "versions", "1.0.0"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sourceRoot, "components", "Button", "component.json"), []byte(`{"libraryId":"rcl:Button","catalogId":"controls.button","displayName":"Button","latest":"1.0.0"}`), 0o644))
	assets, repo := components.BuildService(database, schedule.System(), sourceRoot)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, sourceRoot, log.New(io.Discard, "", 0)).Mount(router)
	componenttests.ModuleWithExecutor(database, assets, sourceRoot, passingExecutor{}, log.New(io.Discard, "", 0)).Mount(router)
	require.Equal(t, http.StatusOK, call(router, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`).Code)

	queue := domain.SharedCaptureQueue()
	mine, err := queue.Acquire(context.Background(), "rcl:Button@1.0.0")
	require.NoError(t, err)
	defer mine()
	other, err := queue.Acquire(context.Background(), "rcl:Other@2.0.0")
	require.NoError(t, err)
	defer other()

	read := func(body string) *componenttestsv1.GetComponentTestQueueResponse {
		response := call(router, testsconnect.ComponentTestsServiceGetComponentTestQueueProcedure, body)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var decoded componenttestsv1.GetComponentTestQueueResponse
		require.NoError(t, protojson.Unmarshal(response.Body.Bytes(), &decoded), response.Body.String())
		return &decoded
	}
	yours := func(queue *componenttestsv1.GetComponentTestQueueResponse) []string {
		var labels []string
		for _, entry := range queue.GetEntries() {
			if entry.GetYours() {
				labels = append(labels, entry.GetLabel())
			}
		}
		return labels
	}

	byCatalogID := read(`{"componentId":"controls.button","version":"1.0.0"}`)
	require.Positive(t, byCatalogID.GetLimit())
	require.Equal(t, []string{"rcl:Button@1.0.0"}, yours(byCatalogID), "the catalog id resolves to the library id the run is labelled with")
	require.Empty(t, yours(read(`{"componentId":"controls.button","version":"9.9.9"}`)), "another version is not the caller's")
	require.Equal(t, []string{"rcl:Button@1.0.0"}, yours(read(`{"componentId":"controls.button"}`)), "without a version every entry of the component is the caller's")
	require.Empty(t, yours(read(`{}`)), "without a component nothing is marked")
	for _, entry := range read(`{}`).GetEntries() {
		if entry.GetLabel() == "rcl:Button@1.0.0" {
			require.True(t, entry.GetRunning())
			require.Zero(t, entry.GetPosition())
			require.NotNil(t, entry.GetStartedAt())
		}
	}
}
