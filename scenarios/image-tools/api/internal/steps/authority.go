package steps

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"image-tools/internal/capability"
)

// A saved strip can have come from another client or a previous release.
// Request approvals are distinct from the obligations sell, public and host,
// which must keep following the work. Support both protobuf JSON spellings.
var ErrApproval = errors.New("Review permissions for this picture in Studio before running the steps.")

func withoutApprovals(s Step, fresh bool) (Step, bool) {
	changed := false
	replace := func(key string, value any) {
		if !changed {
			s.Params = maps.Clone(s.Params)
			changed = true
		}
		if value == nil {
			delete(s.Params, key)
		} else {
			s.Params[key] = value
		}
	}
	for key, value := range s.Params {
		switch key {
		case "fallback_policy", "fallbackPolicy":
			if value != "" && value != "local_only" && value != nil {
				replace(key, nil)
			}
		case "consent_affirmed", "consentAffirmed":
			// A clip card exposes an explicit per-source affirmation. It
			// applies to its first render only, never a transfer or retry.
			if fresh && key == "consent_affirmed" && declaresConsent(s.Tool) {
				continue
			}
			fallthrough
		case "allow_byok", "allowByok", "auto_acquire", "autoAcquire", "allow_reclaim", "allowReclaim",
			"away_ok", "awayOk", "cost_ok", "costOk", "private_ok", "privateOk", "terms_ok", "termsOk":
			if value != false && value != nil {
				replace(key, nil)
			}
		case "adapters":
			adapters, _ := value.([]any)
			var clean []any
			for i, item := range adapters {
				adapter, _ := item.(map[string]any)
				for _, flag := range []string{"license_terms_accepted", "licenseTermsAccepted"} {
					if v := adapter[flag]; v != nil && v != false {
						if clean == nil {
							clean = slices.Clone(adapters)
						}
						a := maps.Clone(adapter)
						delete(a, "license_terms_accepted")
						delete(a, "licenseTermsAccepted")
						clean[i] = a
						break
					}
				}
			}
			if clean != nil {
				replace(key, clean)
			}
		}
	}
	return s, changed
}

func declaresConsent(tool string) bool {
	manifest, ok := capability.Get(tool)
	if !ok || manifest.Engine != capability.EngineVideo {
		return false
	}
	for _, field := range manifest.Settings {
		if field.ID == "consent_affirmed" {
			return true
		}
	}
	return false
}

func submissionParams(ctx context.Context, s Planned) (json.RawMessage, error) {
	params := s.Params
	if step, ok := ctx.Value(likenessKey{}).(string); ok && step != "" && s.ID == step {
		params = make(map[string]any, len(s.Params)+1)
		maps.Copy(params, s.Params)
		params["consent_affirmed"] = true
	}
	if len(params) == 0 {
		return json.RawMessage("{}"), nil
	}
	return json.Marshal(params)
}
