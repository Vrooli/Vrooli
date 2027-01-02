package models

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"github.com/vrooli/vrooli/packages/capacity/modelretention"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
)

type unloadResult = activityedge.ModelUnloadResult

// UnloadIdleManaged uses the owner edge's bound transport. The lifecycle
// lock and resource identity checks still belong to the Ollama mutation.
func UnloadIdleManaged(ctx context.Context, upstream activityedge.Upstream, model string) (unloadResult, error) {
	deps := Default().retentionDeps()
	prepare := deps.PrepareMutation
	deps.PrepareMutation = func(ctx context.Context) (ensure.ManagedModelMutation, error) {
		mutation, err := prepare(ctx)
		if err == nil {
			client := *upstream.Client
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			mutation.Client = &ensure.Client{BaseURL: upstream.BaseURL, HTTP: &client}
		}
		return mutation, err
	}
	return unloadIdle(ctx, deps, model)
}

// UnloadIdle releases one explicitly selected idle worker from memory.
func (h *Handlers) UnloadIdle(args []string) error {
	fs := flag.NewFlagSet("models unload-idle", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	name := fs.String("model", "", "Exact local model name")
	asJSON := fs.Bool("json", false, "Emit the verified residency result")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*name) == "" || fs.NArg() != 0 {
		return fmt.Errorf("models unload-idle requires --model")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var result unloadResult
	var err error
	if runtime.GOOS == "linux" {
		result, err = resources.UnloadIdleResourceModel(ctx, retentionResource, *name)
	} else {
		result, err = unloadIdle(ctx, h.retentionDeps(), *name)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(h.Stdout, result)
	}
	if result.Unloaded {
		_, err := fmt.Fprintf(h.Stdout, "Unloaded %s from memory\n", result.Model)
		return err
	}
	_, err = fmt.Fprintf(h.Stdout, "%s was already unloaded\n", result.Model)
	return err
}

func unloadIdle(ctx context.Context, deps RetentionDeps, model string) (unloadResult, error) {
	result := unloadResult{Model: strings.TrimSpace(model)}
	key := modelretention.CanonicalName(result.Model)
	paths, err := deps.Paths()
	if err != nil {
		return result, err
	}
	release, err := (modelretention.Fence{Dir: paths.FenceDir}).AcquireEviction(key)
	if err != nil {
		return result, fmt.Errorf("acquire idle model fence: %w", err)
	}
	defer release()

	mutation, err := deps.PrepareMutation(ctx)
	if err != nil {
		return result, err
	}
	defer mutation.Release()
	if err := mutation.Verify(ctx); err != nil {
		return result, err
	}
	private := &StoreClient{BaseURL: mutation.Client.BaseURL, HTTP: mutation.Client.HTTP}
	loaded, err := private.loaded(ctx)
	if err != nil {
		return result, err
	}
	if !loaded[key] {
		return result, nil
	}
	result.Resident = true
	if err := mutation.Client.Unload(ctx, result.Model); err != nil {
		return result, err
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		loaded, err := private.loaded(ctx)
		if err != nil {
			return result, err
		}
		if !loaded[key] {
			result.Unloaded, result.Resident = true, false
			return result, nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return result, fmt.Errorf("verify memory release for %s: %w", result.Model, ctx.Err())
		}
	}
}
