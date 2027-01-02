// Command project-service-offer exports the owner's validated, staged
// projection for offline readers. No network, credential or database access.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"

	"offer-desk/internal/serviceoffer"
)

func main() {
	id := flag.String("id", "", "staged offer ID")
	version := flag.Int("version", 0, "exact staged version")
	flag.Parse()
	if err := project(*id, *version); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func project(id string, version int) error {
	record, files, err := serviceoffer.Staged(id, version)
	if err != nil {
		return err
	}
	surfaces, err := serviceoffer.Project(record, files)
	if err != nil {
		return err
	}
	sample, err := fs.ReadFile(files, record.Sample.Path)
	if err != nil {
		return err
	}
	// Keep internal operator notes, evidence and activation material out
	// of publication tooling. Project has verified the exact sample bytes.
	return json.NewEncoder(os.Stdout).Encode(struct {
		Version        int                   `json:"version"`
		Surfaces       serviceoffer.Surfaces `json:"surfaces"`
		DeliveryFormat string                `json:"delivery_format"`
		Sample         string                `json:"sample"`
		SampleSHA256   string                `json:"sample_sha256"`
	}{record.Version, surfaces, record.Delivery.Format, string(sample), record.Sample.SHA256})
}
