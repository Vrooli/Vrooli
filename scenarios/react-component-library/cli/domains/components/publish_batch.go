package components

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/vrooli/cli-core/cliapp"
	componentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components"
)

type publishBatchResult struct {
	Draft   string `json:"draft"`
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	Preview string `json:"preview,omitempty"`
	Error   string `json:"error,omitempty"`
}

var publishDraftVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-draft\.[1-9][0-9]*$`)

func parsePublishBatch(drafts []string, changelog string) ([]*componentsv1.PublishComponentVersionRequest, error) {
	requests := make([]*componentsv1.PublishComponentVersionRequest, 0, len(drafts))
	seen := make(map[string]bool, len(drafts))
	for _, draft := range drafts {
		component, version, found := strings.Cut(strings.TrimSpace(draft), "@")
		if !found || component == "" || !publishDraftVersion.MatchString(version) || strings.ContainsAny(draft, " \t\n\r") {
			return nil, fmt.Errorf("expected component@draft-version, got %q", draft)
		}
		if seen[component] {
			return nil, fmt.Errorf("list each component once: %s", component)
		}
		seen[component] = true
		requests = append(requests, &componentsv1.PublishComponentVersionRequest{Component: component, DraftVersion: version, ChangelogMd: changelog})
	}
	return requests, nil
}

func (h *handlers) versionPublishBatch(ctx cliapp.RunContext) error {
	drafts := ctx.Positionals("draft")
	requests, err := parsePublishBatch(drafts, ctx.Flag("changelog"))
	if err != nil {
		return err
	}
	results := make([]publishBatchResult, len(requests))
	// Allow independent browser work to overlap. The server still owns capture
	// admission and serializes the release mutations.
	jobs := make(chan int)
	var workers sync.WaitGroup
	var output sync.Mutex
	for range min(2, len(requests)) {
		workers.Go(func() {
			for index := range jobs {
				request := requests[index]
				output.Lock()
				fmt.Fprintf(ctx.Stderr(), "Publishing %s…\n", drafts[index])
				output.Unlock()
				resp, err := h.publishVersion(request)
				result := publishBatchResult{Draft: drafts[index], Status: "published"}
				if err != nil {
					result.Status, result.Error = "failed", err.Error()
				} else {
					result.Version, result.Preview = resp.Version.Version, resp.PreviewPath
					if resp.AlreadyPublished {
						result.Status = "already_published"
					}
				}
				results[index] = result
				output.Lock()
				fmt.Fprintf(ctx.Stderr(), "%s: %s\n", result.Draft, strings.ReplaceAll(result.Status, "_", " "))
				if result.Error != "" {
					fmt.Fprintln(ctx.Stderr(), strings.Join(strings.Fields(result.Error), " "))
				}
				output.Unlock()
			}
		})
	}
	for index := range requests {
		jobs <- index
	}
	close(jobs)
	workers.Wait()

	failed := 0
	for _, result := range results {
		if result.Error != "" {
			failed++
		}
	}
	if failed < len(results) {
		fmt.Fprintln(ctx.Stderr(), "Published assets still need consumer adoption. Refresh the installed package, run node packages/react-component-library/tooling/check-consumer.mjs SCENARIO Asset@VERSION, rebuild and verify the served journey.")
	}
	if ctx.JSON() {
		if err := json.NewEncoder(ctx.Stdout()).Encode(results); err != nil {
			return err
		}
	} else {
		lines := make([]string, 0, len(results))
		for _, result := range results {
			if result.Error != "" {
				lines = append(lines, fmt.Sprintf("%s: %s", result.Draft, result.Error))
			} else {
				lines = append(lines, fmt.Sprintf("%s → %s (%s)", result.Draft, result.Version, strings.ReplaceAll(result.Status, "_", " ")))
			}
		}
		if err := ctx.RenderMutation(cliapp.MutationReport{Result: lines}); err != nil {
			return err
		}
	}
	if failed != 0 {
		return fmt.Errorf("%d of %d drafts could not be published", failed, len(results))
	}
	return nil
}
