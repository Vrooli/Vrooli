package main

import (
	"context"
	"encoding/json"
	"image-tools/internal/adapters"
	"image-tools/internal/catalogstate"
	"image-tools/internal/models"
	"image-tools/internal/safety"
	"net/http"
	"slices"
)

func decisionContext(next http.Handler, d *safety.Decisions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(safety.WithDecisions(r.Context(), d)))
	})
}

func installedHash(records *catalogstate.Installs, id string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		row, ok, err := records.Get(ctx, id)
		if err != nil || !ok || !row.Installed {
			return "", err
		}
		return row.Checksum, nil
	}
}

func modelFacts(installer *models.Installer, evaluator models.RightsEvaluator) func(context.Context, string) (safety.Artifact, error) {
	return func(ctx context.Context, id string) (safety.Artifact, error) {
		m, err := installer.Resolve(ctx, id)
		if err != nil {
			return safety.Artifact{}, err
		}
		fact := func(use string) string {
			// An unresolved grant can raise a question only when the owner
			// has not already restricted this use in the curated catalog.
			if entry, ok := installer.Reg.Gate(id); ok && slices.Contains(entry.GatedUses, use) {
				return "no"
			}
			result, err := models.EvaluateCurrentModelRights(ctx, evaluator, m, use)
			if err == nil {
				switch result.Status {
				case "denied":
					return "no"
				case "allowed":
					return "yes"
				}
			}
			if use == models.RightsUseLocalInference {
				return "yes"
			}
			return "ask"
		}
		var rights struct {
			SHA256 string `json:"sha256"`
		}
		_ = json.Unmarshal(m.Rights, &rights)
		if rights.SHA256 == "" {
			rights.SHA256 = m.Source.Checksum.Value
		}
		out := safety.Artifact{Hash: rights.SHA256, Run: fact(models.RightsUseLocalInference), Sell: fact(models.RightsUseMonetizedUse), Host: fact(models.RightsUseHostedInference), Adult: m.CapabilityLabels.NSFWCapable}
		if installer.State != nil {
			out.InstalledHash = installedHash(installer.State.Installs, id)
		}
		return out, nil
	}
}
func adapterFacts(installer *adapters.Installer) func(context.Context, string) (safety.Artifact, error) {
	return func(ctx context.Context, id string) (safety.Artifact, error) {
		a, err := installer.Resolve(ctx, id)
		if err != nil {
			return safety.Artifact{}, err
		}
		// Styles currently carry a license label only. A label cannot prove a grant.
		sell := "ask"
		if a.CapabilityLabels.CommercialUse == models.CommercialUseNo {
			sell = "no"
		}
		out := safety.Artifact{Hash: a.Source.Checksum.Value, Sell: sell}
		if installer.State != nil {
			out.InstalledHash = installedHash(installer.State, id)
		}
		return out, nil
	}
}
