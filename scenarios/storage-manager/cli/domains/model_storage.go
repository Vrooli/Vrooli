package domains

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"text/tabwriter"

	"github.com/vrooli/cli-core/cliutil"
)

// Keep the text projection small. The JSON branch preserves the complete
// response, including owner previews and receipts unknown to this CLI version.
type modelStorageSummary struct {
	ObservedAt string `json:"observed_at"`
	Coverage   struct {
		Status string `json:"status"`
		Scope  string `json:"scope"`
	} `json:"coverage"`
	AllocatedBytes *uint64                   `json:"allocated_bytes"`
	Roots          []modelStorageRootSummary `json:"roots"`
	Comparison     *modelStorageComparison   `json:"comparison"`
}

type modelStorageRootSummary struct {
	ID             string  `json:"id"`
	Owner          string  `json:"owner"`
	Entry          string  `json:"entry"`
	Path           string  `json:"path"`
	Status         string  `json:"status"`
	Policy         string  `json:"policy"`
	PolicyReason   string  `json:"policy_reason"`
	AllocatedBytes *uint64 `json:"allocated_bytes"`
	BudgetBytes    *uint64 `json:"budget_bytes"`
}

type modelStorageComparison struct {
	PriorObservedAt string              `json:"prior_observed_at"`
	Evidence        string              `json:"evidence"`
	Roots           []modelStorageDelta `json:"roots"`
}

type modelStorageDelta struct {
	RootID string `json:"root_id"`
	Bytes  *int64 `json:"allocated_delta_bytes"`
}

func modelStorageCommand(client httpDoer, base string, output io.Writer) func([]string) error {
	return func(args []string) error {
		flags := flag.NewFlagSet("storage models", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		asJSON := cliutil.JSONFlag(flags)
		gaps := flags.Bool("gaps", false, "show only uncovered or unknown roots")
		if err := cliutil.ParseInterspersed(flags, args); err != nil {
			return err
		}
		if flags.NArg() != 0 || (*asJSON && *gaps) {
			return fmt.Errorf("usage: storage-manager storage models [--json | --gaps]")
		}
		req, err := http.NewRequest(http.MethodGet, base+"/api/v1/storage/models", nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("read model storage: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("read model storage: %s", resp.Status)
		}
		if *asJSON {
			_, err = io.Copy(output, resp.Body)
			return err
		}
		var summary modelStorageSummary
		if err := json.NewDecoder(resp.Body).Decode(&summary); err != nil {
			return fmt.Errorf("decode model storage: %w", err)
		}
		return renderModelStorage(output, summary, *gaps)
	}
}

func renderModelStorage(output io.Writer, summary modelStorageSummary, gapsOnly bool) error {
	table := tabwriter.NewWriter(output, 0, 4, 2, ' ', 0)
	fmt.Fprintf(table, "Model storage observed %s\n", summary.ObservedAt)
	fmt.Fprintf(table, "Coverage %s · %s · %s measured\n\n",
		summary.Coverage.Status, summary.Coverage.Scope, modelStorageBytes(summary.AllocatedBytes))
	changes := map[string]int64{}
	if comparison := summary.Comparison; comparison != nil {
		if comparison.PriorObservedAt != "" {
			fmt.Fprintf(table, "Measured change since %s\n", comparison.PriorObservedAt)
		} else if comparison.Evidence != "" {
			fmt.Fprintf(table, "Measured change unavailable. %s\n", comparison.Evidence)
		}
		for _, root := range comparison.Roots {
			if root.Bytes != nil {
				changes[root.RootID] = *root.Bytes
			}
		}
	}
	fmt.Fprintln(table, "OWNER / ENTRY\tPOLICY\tSCAN\tALLOCATED\tBUDGET\tCHANGE\tPATH / REASON")
	for _, root := range summary.Roots {
		if gapsOnly && !root.hasCoverageGap() {
			continue
		}
		change := "—"
		if bytes, ok := changes[root.ID]; ok {
			change = fmt.Sprintf("%+.2f GiB", float64(bytes)/(1<<30))
		}
		fmt.Fprintf(table, "%s / %s\t%s\t%s\t%s\t%s\t%s\t%s\n", root.Owner, root.Entry,
			root.Policy, root.Status, modelStorageBytes(root.AllocatedBytes), modelStorageBytes(root.BudgetBytes), change, root.Path)
		if root.PolicyReason != "" {
			fmt.Fprintf(table, "\t\t\t\t\t\t%s\n", root.PolicyReason)
		}
	}
	return table.Flush()
}

func (root modelStorageRootSummary) hasCoverageGap() bool {
	return root.Status != "absent" && (root.Policy == "uncovered" || root.Policy == "unknown" || root.Status == "unknown" || root.Status == "partial")
}

func modelStorageBytes(value *uint64) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%.2f GiB", float64(*value)/(1<<30))
}
