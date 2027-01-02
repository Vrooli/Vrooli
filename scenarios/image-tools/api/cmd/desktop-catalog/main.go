// Command desktop-catalog prepares a private build tree. It never writes
// into the working application's catalog or changes personal-use rights.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/vrooli/ai-provider-go/policy"

	"image-tools/internal/adapters"
	"image-tools/internal/capability"
	"image-tools/internal/entitlement"
	"image-tools/internal/models"
	"image-tools/internal/opid"
	"image-tools/internal/verdicts"
)

// The buyer's organization is unknown at build time. Do not assume that
// revenue or user thresholds are met. No weights are included in this build.
func saleAllowed(m models.Model) bool {
	var facts policy.ArtifactRights
	if json.Unmarshal(m.Rights, &facts) != nil {
		return false
	}
	now := time.Now().UTC()
	c := policy.RightsContext{ID: "desktop", Version: "1", RevenueStatus: "unknown", Source: "unidentified purchaser", AsOf: now.Format(time.DateOnly)}
	return policy.EvaluateRights(&facts, policy.RightsUseMonetizedUse, c, now).Status == policy.RightsAllowed
}

func project(full *models.Registry) (seed, manifest []byte, tools *capability.Registry, err error) {
	var rows []models.Model
	allowed, defaults := map[string]bool{}, map[string]bool{}
	excluded := func(id string) bool { return id == opid.FaceSwap || id == opid.VideoFaceSwap }
	for _, m := range full.Models() {
		if !saleAllowed(m) {
			continue
		}
		m.Operations = slices.DeleteFunc(slices.Clone(m.Operations), excluded)
		if len(m.Operations) == 0 {
			continue
		}
		m.DefaultFor = slices.DeleteFunc(slices.Clone(m.DefaultFor), excluded)
		for _, op := range m.DefaultFor {
			defaults[op] = true
		}
		allowed[m.ID] = true
		rows = append(rows, m)
	}
	// A default may have been excluded. Keep seed order among eligible
	// alternatives. Explicit-only or disabled rows must stay that way.
	for i, m := range rows {
		if !m.Enabled || m.CapabilityLabels.ExplicitUseOnly {
			continue
		}
		for _, op := range m.Operations {
			if !defaults[op] {
				rows[i].DefaultFor = append(rows[i].DefaultFor, op)
				defaults[op] = true
			}
		}
	}
	seed, err = json.Marshal(map[string]any{"schema_version": full.SchemaVersion(), "models": rows, "blocklist": full.Blocklist()})
	if err != nil {
		return nil, nil, nil, err
	}
	if _, err := models.Parse(seed); err != nil {
		return nil, nil, nil, err
	}
	manifest, tools, err = capability.Subset(func(m capability.Manifest) bool {
		if excluded(m.ID) || excluded(m.ModelOperation) {
			return false
		}
		p := m.Preset
		return p == nil || (!excluded(p.Runs) && (p.Model == "" || allowed[p.Model]) && len(p.Adapters) == 0)
	})
	return seed, manifest, tools, err
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("expected a new staging directory")
	}
	dir := os.Args[1]
	check := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}
	check(os.Mkdir(dir, 0700))
	write := func(name string, b []byte) { check(os.WriteFile(filepath.Join(dir, name), b, 0600)) }
	if file := os.Getenv("DESKTOP_ENTITLEMENT_CONFIG"); file != "" {
		if !filepath.IsAbs(file) {
			log.Fatal("DESKTOP_ENTITLEMENT_CONFIG must be an absolute path")
		}
		raw, err := os.ReadFile(file)
		check(err)
		store, err := entitlement.ParsePackage(raw)
		check(err)
		if store == nil {
			log.Fatal("expected a release timestamp and public signing keys")
		}
		write("desktop.json", raw)
	}
	full, err := models.Load()
	check(err)
	seed, manifest, tools, err := project(full)
	check(err)
	catalog, err := models.Parse(seed)
	check(err)
	write("registry.seed.json", seed)
	write("manifests.seed.json", manifest)
	runners, err := tools.RenderTechniques()
	check(err)
	write("techniques.generated.go", []byte(runners))
	write("tools.generated.ts", []byte(tools.RenderTS()))
	// No adapters yet carry evaluator-readable distribution facts.
	stack, err := adapters.Load()
	check(err)
	empty, err := json.Marshal(map[string]any{"schema_version": stack.SchemaVersion(), "adapters": []any{}})
	check(err)
	write("adapters.seed.json", empty)
	evidence, err := verdicts.LoadSeed()
	check(err)
	evidence.Claims = slices.DeleteFunc(evidence.Claims, func(c verdicts.Claim) bool {
		_, ok := catalog.ByID(c.ModelID)
		return !ok || (c.Operation != verdicts.AllOperations && !tools.Has(c.Operation))
	})
	claims, err := json.Marshal(evidence)
	check(err)
	write("evidence.seed.json", claims)
	fmt.Printf("Desktop catalog includes %d of %d model entries, %d tools and no weights\n", len(catalog.Models()), len(full.Models()), len(tools.Catalog().Tools))
}
