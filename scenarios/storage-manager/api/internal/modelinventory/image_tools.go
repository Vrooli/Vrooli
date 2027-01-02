package modelinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	models "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	modelsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

const imageToolsOwner = "image-tools"

type imageObservation struct {
	ownerReport *models.GetModelStorageResponse
	managedRoot string
	cacheRoot   string
	reportErr   error
	locationErr error
}

type imageToolsReader struct {
	client  *http.Client
	resolve func(context.Context, string) (string, error)
}

func newImageToolsReader() imageToolsReader {
	return imageToolsReader{
		// Scenario discovery's final fallback only asks the lifecycle for the
		// port of an already running scenario.
		resolve: discovery.ResolveScenarioURLDefault,
		client: &http.Client{
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (r imageToolsReader) observe(ctx context.Context) imageObservation {
	base, err := r.resolve(ctx, imageToolsOwner)
	if err != nil {
		return imageObservation{reportErr: err, locationErr: err}
	}
	base = strings.TrimRight(base, "/")
	var out imageObservation
	type locations struct {
		managed, cache string
		err            error
	}
	rootResult := make(chan locations, 1)
	go func() {
		managed, cache, err := r.readPaths(ctx, base)
		rootResult <- locations{managed, cache, err}
	}()
	client := modelsconnect.NewModelsServiceClient(r.client, base, connect.WithReadMaxBytes(4<<20))
	response, err := client.GetModelStorage(ctx, connect.NewRequest(&models.GetModelStorageRequest{ReceiptLimit: receiptLimit}))
	if err == nil {
		out.ownerReport = response.Msg
		if response.Msg.GetReport() == nil {
			err = errors.New("Image Tools returned no model storage report")
		}
	}
	out.reportErr = err
	paths := <-rootResult
	out.managedRoot, out.cacheRoot, out.locationErr = paths.managed, paths.cache, paths.err
	return out
}

func (r imageToolsReader) readPaths(ctx context.Context, base string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/models/containment", nil)
	if err != nil {
		return "", "", err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("Image Tools containment returned HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Env struct {
			ManagedRoot string `json:"managed_root"`
			CacheRoot   string `json:"cache_root"`
		} `json:"env"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&doc); err != nil {
		return "", "", err
	}
	managed, cache := doc.Env.ManagedRoot, doc.Env.CacheRoot
	if !filepath.IsAbs(managed) || filepath.Dir(managed) == managed || !filepath.IsAbs(cache) || filepath.Dir(cache) == cache {
		return "", "", errors.New("Image Tools did not report valid absolute model and cache roots")
	}
	return filepath.Clean(managed), filepath.Clean(cache), nil
}

func (o imageObservation) appendRoots(report *Report, policy rootPolicy) {
	if o.locationErr != nil {
		report.Coverage.Evidence = append(report.Coverage.Evidence, "Image Tools effective model locations: "+o.locationErr.Error())
		return
	}
	for _, path := range []struct{ entry, path string }{
		{"models", filepath.Join(o.managedRoot, "models")},
		{"adapters", filepath.Join(o.managedRoot, "adapters")},
		{"model_staging", filepath.Join(o.managedRoot, "staging")},
		{"model_cache", o.cacheRoot},
	} {
		rootPolicy := policy
		switch path.entry {
		case "adapters":
			rootPolicy = protectedAdapters()
		case "model_cache":
			rootPolicy.policy = Uncovered
			rootPolicy.reason = "Image Tools contains these cache files here. Its model offload report does not cover these bytes."
		}
		report.Roots = append(report.Roots, Root{
			ID: imageToolsOwner + "/" + path.entry + "/effective", Owner: imageToolsOwner, Entry: path.entry,
			Kind: "owner_reported", Path: path.path, Policy: rootPolicy.policy, PolicyReason: rootPolicy.reason,
		})
	}
}

func protectedAdapters() rootPolicy {
	return rootPolicy{Protected, "Image Tools retains selected adapters. Its model offload policy does not manage this root."}
}

func (o imageObservation) policy() rootPolicy {
	if o.reportErr != nil {
		return rootPolicy{Unknown, "The Image Tools owner storage report is unavailable."}
	}
	policy := o.ownerReport.GetReport().GetPolicy()
	if policy == nil {
		return rootPolicy{Unknown, "Image Tools did not report its effective offload policy."}
	}
	if policy.GetAutoOffload() {
		return rootPolicy{Automatic, "Image Tools may offload eligible model weights according to its adaptive headroom policy."}
	}
	return rootPolicy{ApprovalRequired, "Image Tools automatic offload is disabled. Operators can request offload through the owner."}
}

func (o imageObservation) report() ImageTools {
	if o.reportErr != nil {
		return ImageTools{Status: "unknown", Evidence: o.reportErr.Error()}
	}
	report := o.ownerReport.GetReport()
	payload, err := (protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}).Marshal(report)
	if err != nil {
		return ImageTools{Status: "unknown", Evidence: err.Error()}
	}
	result := ImageTools{Status: "observed", Report: payload}
	policy := o.policy()
	for _, model := range report.GetCandidates() {
		p, reason := policy.policy, policy.reason
		if holds := model.GetProtected(); len(holds) != 0 {
			p, reason = Protected, strings.Join(holds, ", ")
		}
		result.ModelVerdicts = append(result.ModelVerdicts, ModelVerdict{Owner: imageToolsOwner, Model: model.GetModelId(), Policy: p, PolicyReason: reason})
	}
	return result
}
