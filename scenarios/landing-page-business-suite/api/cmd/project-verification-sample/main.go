// Command project-verification-sample packages only the two recorded,
// synthetic checkout examples. It has no database, browser or network path.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"

	"landing-page-business-suite-api/internal/verificationbundle"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

const sample = "../ui/public/services/website-verification/sample"

// Accept only the fields, casing and ordering emitted by the report owner.
// Silently dropping an unexpected property here could still expose its
// original bytes in the linked JSON file.
func producerJSON(raw []byte, value any) bool {
	safe, err := json.Marshal(value)
	var compact bytes.Buffer
	return err == nil && json.Compact(&compact, raw) == nil && bytes.Equal(compact.Bytes(), safe)
}

func project(sample string) (map[string][]byte, error) {
	raw, err := os.ReadFile(filepath.Join(sample, "check.json"))
	if err != nil {
		return nil, err
	}
	input, err := verification.ParseInput(raw)
	if err != nil || input.URL != "https://example.com/release" || input.Profile != "standard" ||
		input.ExpectText != "Weekend pickup" || input.Interaction == nil ||
		*input.Interaction != (verification.Interaction{Click: "Show hours", ExpectText: "Saturday"}) {
		return nil, errors.New("only the synthetic coffee shop sample may be packaged")
	}
	archives := make(map[string][]byte, 2)
	reports := make(map[string]verification.Report, 2)
	for _, stage := range []string{"before", "after"} {
		folder := filepath.Join(sample, stage)
		raw, err := os.ReadFile(filepath.Join(folder, "report.json"))
		if err != nil {
			return nil, err
		}
		var report verification.Report
		if json.Unmarshal(raw, &report) != nil || report.SiteGrant != nil {
			return nil, errors.New("invalid public sample report")
		}
		manifest, err := verificationbundle.ReportJSON(report)
		if err != nil || !bytes.Equal(raw, manifest) {
			return nil, errors.New("linked report must exactly match the buyer manifest")
		}
		root, err := os.OpenRoot(folder)
		if err != nil {
			return nil, err
		}
		archive, err := verificationbundle.Build(input, "", report, root.ReadFile)
		root.Close()
		if err != nil {
			return nil, err
		}
		archives[stage] = archive
		reports[stage] = report
	}
	comparison, err := verification.Compare(reports["before"], reports["after"])
	if err != nil || comparison.Fixes != 1 || comparison.Unchanged != 13 || len(comparison.Changes) != 1 ||
		comparison.Changes[0].Before.Name != "layout" || comparison.Changes[0].Before.Viewport != "mobile" {
		return nil, errors.New("the sample no longer shows a single mobile layout repair")
	}
	raw, err = os.ReadFile(filepath.Join(sample, "after", "comparison.json"))
	if err != nil || !producerJSON(raw, comparison) {
		return nil, errors.New("comparison must match the two published reports")
	}
	return archives, nil
}

func main() {
	archives, err := project(sample)
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(archives); err != nil {
		log.Fatal(err)
	}
}
