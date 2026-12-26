package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/workflows"
	repocontract "github.com/vrooli/repo-contract-go"
	"google.golang.org/protobuf/encoding/protojson"
)

type scenarioAsset struct {
	ID            string              `json:"id"`
	Scenario      string              `json:"scenario"`
	Path          string              `json:"path"`
	Kind          workflows.AssetType `json:"kind"`
	Name          string              `json:"name"`
	StepCount     int                 `json:"step_count"`
	ExecutionMode string              `json:"execution_mode,omitempty"`
	Eligible      bool                `json:"eligible"`
	Invalid       bool                `json:"invalid,omitempty"`
	Requirements  []string            `json:"requirements,omitempty"`
}
type indexedSource struct {
	item  scenarioAsset
	asset workflows.WorkflowAsset
}

type catalogSnapshot struct {
	Assets      []scenarioAsset `json:"assets"`
	Unavailable []string        `json:"unavailable"`
	IndexedAt   int64           `json:"indexed_at"`
	sources     map[string]indexedSource
}
type catalogIndex struct {
	mu       sync.Mutex
	root     string
	snapshot *catalogSnapshot
}

func newCatalog() *catalogIndex {
	root, _ := repocontract.ResolveTopLevelDirFromEnvOrCWD("scenarios")
	return &catalogIndex{root: root}
}

var unavailable = problem{503, "catalog_unavailable", "This installation does not have a readable scenario workspace."}

// A full scan is shared by connected operators. The index contains checked-in
// metadata, never drafts, run data or an execution grant. A source read below
// verifies the owner's digest again instead of trusting a cached path.
func (c *catalogIndex) load(ctx context.Context, now time.Time, refresh bool) (*catalogSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snapshot != nil && now.UnixMilli()-c.snapshot.IndexedAt < 60_000 && !refresh {
		return c.snapshot, nil
	}
	if c.root == "" {
		return nil, unavailable
	}
	dirs, err := os.ReadDir(c.root)
	if err != nil {
		return nil, unavailable
	}
	// Each scenario has its own scanner. Bound in-flight decodes and merge
	// in directory order so parallel reads never change the visible order.
	type scan struct {
		sources []indexedSource
		failed  bool
	}
	results := make([]scan, len(dirs))
	pending := make(chan int, len(dirs))
	for i, dir := range dirs {
		if dir.IsDir() && !strings.HasPrefix(dir.Name(), ".") {
			pending <- i
		}
	}
	close(pending)
	var group sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 4, len(pending)) {
		group.Go(func() {
			for i := range pending {
				if ctx.Err() != nil {
					return
				}
				entries, err := c.scanScenario(dirs[i].Name())
				results[i] = scan{sources: entries, failed: err != nil}
			}
		})
	}
	group.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snap := &catalogSnapshot{Assets: []scenarioAsset{}, Unavailable: []string{}, IndexedAt: now.UnixMilli(), sources: map[string]indexedSource{}}
	for i, result := range results {
		if result.failed {
			snap.Unavailable = append(snap.Unavailable, dirs[i].Name())
			continue
		}
		for _, src := range result.sources {
			snap.Assets = append(snap.Assets, src.item)
			snap.sources[src.item.ID] = src
		}
	}
	c.snapshot = snap
	return snap, nil
}

func (c *catalogIndex) scanScenario(name string) ([]indexedSource, error) {
	sources, _, err := c.scenario(name)
	return sources, err
}

func (c *catalogIndex) scenario(name string) ([]indexedSource, *workflows.ScenarioWorkflowCatalog, error) {
	base := filepath.Join(c.root, name)
	info, err := os.Lstat(base)
	if err != nil || !info.IsDir() {
		return nil, nil, unavailable
	}
	info, err = os.Lstat(filepath.Join(base, "bas"))
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil || !info.IsDir() {
		return nil, nil, unavailable
	}
	catalog, checks, err := workflows.ScanForValidation(base)
	if err != nil {
		return nil, nil, err
	}
	result := make([]indexedSource, 0, len(catalog.Assets))
	assessments := catalog.ObserverAssessments()
	for _, asset := range catalog.Assets {
		if asset.Type == workflows.AssetTypeSeed {
			continue
		}
		hash := sha256.Sum256([]byte(asset.ID))
		item := scenarioAsset{
			ID: hex.EncodeToString(hash[:16]), Scenario: name, Path: asset.Path, Kind: asset.Type,
			Name: asset.Name, StepCount: asset.NodeCount, ExecutionMode: asset.ExecutionMode,
			Invalid: asset.ParseError != "" || len(asset.EnvelopeUnknownFields) > 0 || checks[asset.Path].SchemaError != nil || asset.Type == workflows.AssetTypeRegistryOnly,
		}
		if item.Name == "" {
			item.Name = strings.TrimSuffix(filepath.Base(item.Path), ".json")
		}
		for _, link := range asset.Requirements {
			item.Requirements = append(item.Requirements, link.ID)
		}
		item.Eligible = !item.Invalid && item.StepCount > 0 && assessments[asset.Path].Eligible &&
			(asset.Type == workflows.AssetTypeCase || asset.Type == workflows.AssetTypeFlow) && len(asset.Dependencies) == 0
		result = append(result, indexedSource{item: item, asset: asset})
	}
	return result, catalog, nil
}

func (s *service) listCatalog(r *http.Request, _ string) (any, error) {
	return s.catalog.load(r.Context(), s.now(), r.URL.Query().Get("refresh") == "1")
}

func (s *service) source(r *http.Request, _ string) (any, error) {
	snap, err := s.catalog.load(r.Context(), s.now(), false)
	if err != nil {
		return nil, err
	}
	id := mux.Vars(r)["id"]
	src, ok := snap.sources[id]
	asset := src.asset
	if !ok || asset.Type == workflows.AssetTypeRegistryOnly || asset.ParseError != "" {
		return nil, missing
	}
	base := filepath.Join(s.catalog.root, asset.Scenario)
	data, err := asset.ReadSource(base, 2<<20)
	if errors.Is(err, workflows.ErrSourceChanged) {
		return nil, conflict("The workflow changed. Refresh the scenario index and review the new definition.")
	}
	if err != nil {
		return nil, missing
	}
	definition, err := workflows.DecodeDefinitionJSON(data)
	if err != nil {
		return nil, invalid("The workflow does not match the current browser definition. Check it in Workflow Health.")
	}
	canonical, err := protojson.Marshal(definition)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	out := map[string]any{"definition": json.RawMessage(canonical), "digest": hex.EncodeToString(digest[:]), "description": asset.Description}
	out["asset"] = src.item
	// The browser compiler resolves @selector and @scenario/self relative
	// to the checked-in scenario, never a caller-supplied path.
	if src.item.Eligible {
		out["project_root"] = base
	}
	return out, nil
}
