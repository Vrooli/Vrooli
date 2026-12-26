package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// PortabilityDeclaration names the platforms and required routes in the
// per-platform portability matrix.
type PortabilityDeclaration struct {
	SchemaVersion  int                 `json:"schema_version"`
	Condition      string              `json:"condition"`
	Platforms      []PortabilityTarget `json:"platforms"`
	RequiredRoutes []string            `json:"required_routes"`
}

// PortabilityTarget is one platform row.
type PortabilityTarget struct {
	ID   string `json:"id"`
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// ProfileSample is one measured evidence profile carried by a receipt.
type ProfileSample struct {
	RouteID    string  `json:"route_id"`
	Phase      string  `json:"phase"`
	LatencyMs  float64 `json:"latency_ms"`
	MemoryMB   float64 `json:"memory_mb"`
	DiskMB     float64 `json:"disk_mb"`
	CostMicros int64   `json:"cost_micros"`
	Source     string  `json:"source"`
	MeasuredAt string  `json:"measured_at"`
}

// PortabilityReceipt is one node's measured platform report. A receipt with
// an empty Node or a non-passed Outcome never qualifies a platform.
type PortabilityReceipt struct {
	Platform   string          `json:"platform"`
	Node       string          `json:"node"`
	OSVersion  string          `json:"os_version"`
	Arch       string          `json:"architecture"`
	Outcome    string          `json:"outcome"`
	ObservedAt string          `json:"observed_at"`
	Profiles   []ProfileSample `json:"profiles"`
}

// PortabilityReceiptFile is the on-disk receipt document.
type PortabilityReceiptFile struct {
	SchemaVersion int                  `json:"schema_version"`
	Receipts      []PortabilityReceipt `json:"receipts"`
}

// MatrixRow is one truthful platform result generated from receipts.
type MatrixRow struct {
	Platform          string   `json:"platform"`
	OS                string   `json:"os"`
	Arch              string   `json:"arch"`
	Status            string   `json:"status"`
	Qualified         bool     `json:"qualified"`
	Node              string   `json:"node,omitempty"`
	Reason            string   `json:"reason,omitempty"`
	ReceiptObservedAt string   `json:"receipt_observed_at,omitempty"`
	Routes            []string `json:"routes,omitempty"`
}

// PortabilityMatrix is the generated document.
type PortabilityMatrix struct {
	SchemaVersion  int         `json:"schema_version"`
	GeneratedFrom  string      `json:"generated_from"`
	Condition      string      `json:"condition"`
	RequiredRoutes []string    `json:"required_routes"`
	Rows           []MatrixRow `json:"rows"`
}

// NoNodeStatus is the exact truthful cell for a platform with no node receipt.
const NoNodeStatus = "unqualified, no node"

// BuildPortabilityMatrix turns receipts into a per-platform matrix. It fails
// closed: missing, unidentified, duplicate, failed or incomplete receipts
// never qualify a platform, and a platform with no receipt says exactly
// "unqualified, no node".
func BuildPortabilityMatrix(decl PortabilityDeclaration, receipts PortabilityReceiptFile) (PortabilityMatrix, error) {
	if decl.SchemaVersion != 1 {
		return PortabilityMatrix{}, fmt.Errorf("portability declaration schema_version must be 1")
	}
	if receipts.SchemaVersion != 1 {
		return PortabilityMatrix{}, fmt.Errorf("portability receipts schema_version must be 1")
	}
	if len(decl.Platforms) == 0 {
		return PortabilityMatrix{}, errors.New("portability declaration requires platforms")
	}
	if len(decl.RequiredRoutes) == 0 {
		return PortabilityMatrix{}, errors.New("portability declaration requires required_routes")
	}
	known := map[string]PortabilityTarget{}
	for _, p := range decl.Platforms {
		if strings.TrimSpace(p.ID) == "" || p.OS == "" || p.Arch == "" {
			return PortabilityMatrix{}, errors.New("portability platform requires id, os and arch")
		}
		if _, dup := known[p.ID]; dup {
			return PortabilityMatrix{}, fmt.Errorf("duplicate portability platform %q", p.ID)
		}
		known[p.ID] = p
	}
	byPlatform := map[string]PortabilityReceipt{}
	for _, r := range receipts.Receipts {
		if _, ok := known[r.Platform]; !ok {
			return PortabilityMatrix{}, fmt.Errorf("receipt references undeclared platform %q", r.Platform)
		}
		if _, dup := byPlatform[r.Platform]; dup {
			return PortabilityMatrix{}, fmt.Errorf("duplicate receipt for platform %q", r.Platform)
		}
		byPlatform[r.Platform] = r
	}
	required := append([]string(nil), decl.RequiredRoutes...)
	sort.Strings(required)
	out := PortabilityMatrix{SchemaVersion: 1, GeneratedFrom: "receipts", Condition: decl.Condition, RequiredRoutes: required}
	for _, target := range decl.Platforms {
		row := MatrixRow{Platform: target.ID, OS: target.OS, Arch: target.Arch}
		receipt, present := byPlatform[target.ID]
		if !present || strings.TrimSpace(receipt.Node) == "" {
			row.Status = NoNodeStatus
			row.Reason = "no node receipt for this platform"
			out.Rows = append(out.Rows, row)
			continue
		}
		row.Node = receipt.Node
		row.ReceiptObservedAt = receipt.ObservedAt
		if receipt.Outcome != "passed" {
			row.Status = "unqualified, " + nonempty(receipt.Outcome, "no outcome")
			row.Reason = "receipt did not pass"
			out.Rows = append(out.Rows, row)
			continue
		}
		covered := map[string]map[string]ProfileSample{}
		for _, p := range receipt.Profiles {
			if p.RouteID == "" || p.Phase == "" || p.Source == "" || p.MeasuredAt == "" || p.LatencyMs <= 0 {
				return PortabilityMatrix{}, fmt.Errorf("receipt for %s carries an unmeasured profile row", target.ID)
			}
			if covered[p.RouteID] == nil {
				covered[p.RouteID] = map[string]ProfileSample{}
			}
			if _, dup := covered[p.RouteID][p.Phase]; dup {
				return PortabilityMatrix{}, fmt.Errorf("receipt for %s duplicates %s/%s", target.ID, p.RouteID, p.Phase)
			}
			covered[p.RouteID][p.Phase] = p
		}
		var missing []string
		for _, id := range required {
			for _, phase := range []string{"cold", "warm", "peak"} {
				if _, ok := covered[id][phase]; !ok {
					missing = append(missing, id+"/"+phase)
				}
			}
		}
		if len(missing) > 0 {
			row.Status = "unqualified, incomplete profiles"
			row.Reason = "missing: " + strings.Join(missing, ", ")
			out.Rows = append(out.Rows, row)
			continue
		}
		row.Status = "qualified"
		row.Qualified = true
		row.Routes = append([]string(nil), required...)
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

func nonempty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
