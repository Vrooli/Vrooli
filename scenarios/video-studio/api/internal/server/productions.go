package server

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math/rand"
	"net/http"
	"sort"
	"strings"
	"time"

	"video-studio/internal/store"
)

func (s *Server) handleSyncRegistries(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Stages          []store.StageDef             `json:"stages"`
		Hooks           []store.HookRecord           `json:"hooks"`
		AdFormats       []store.AdFormatRecord       `json:"ad_formats"`
		VariantAxes     []store.VariantAxis          `json:"variant_axes"`
		Adapters        []store.AdapterRecord        `json:"adapters"`
		Capabilities    []map[string]any             `json:"capabilities"`
		Channels        []map[string]any             `json:"channels"`
		Kits            []map[string]any             `json:"kits"`
		Styles          []map[string]any             `json:"styles"`
		CaptionKits     []map[string]any             `json:"caption_kits"`
		StyleDimensions []store.StyleDimensionRecord `json:"style_dimensions"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	ctx := r.Context()
	counts := map[string]int{}
	for _, stage := range body.Stages {
		if stage.ID == "" {
			continue
		}
		if err := s.store.UpsertStageDef(ctx, stage); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["stages"]++
	}
	for _, hook := range body.Hooks {
		if hook.ID == "" {
			continue
		}
		if err := s.store.UpsertHook(ctx, hook); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["hooks"]++
	}
	for _, format := range body.AdFormats {
		if format.ID == "" {
			continue
		}
		if err := s.store.UpsertAdFormat(ctx, format); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["ad_formats"]++
	}
	for _, adapter := range body.Adapters {
		if adapter.ID == "" {
			continue
		}
		if err := s.store.UpsertAdapter(ctx, adapter); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["adapters"]++
	}
	for _, capability := range body.Capabilities {
		if mapString(capability, "id") == "" {
			continue
		}
		if err := s.store.UpsertCapability(ctx, capability); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["capabilities"]++
	}
	for _, channel := range body.Channels {
		if mapString(channel, "id") == "" {
			continue
		}
		if err := s.store.UpsertChannel(ctx, channel); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["channels"]++
	}
	for _, kit := range body.Kits {
		if mapString(kit, "id") == "" {
			continue
		}
		if err := s.store.UpsertProductionKit(ctx, kit); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["kits"]++
	}
	for _, style := range body.Styles {
		if mapString(style, "id") == "" {
			continue
		}
		if err := s.store.UpsertStyle(ctx, style); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["styles"]++
	}
	for _, kit := range body.CaptionKits {
		if mapString(kit, "id") == "" {
			continue
		}
		if err := s.store.UpsertCaptionKit(ctx, kit); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["caption_kits"]++
	}
	for _, axis := range body.VariantAxes {
		if axis.ID == "" {
			continue
		}
		if err := s.store.UpsertVariantAxis(ctx, axis); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["variant_axes"]++
	}
	for _, dim := range body.StyleDimensions {
		if dim.Kind == "" || dim.ID == "" {
			continue
		}
		if err := s.store.UpsertStyleDimension(ctx, dim); err != nil {
			writeError(w, http.StatusInternalServerError, "sync_failed", err.Error())
			return
		}
		counts["style_dimensions"]++
	}
	writeJSON(w, http.StatusOK, map[string]any{"synced": counts})
}

func (s *Server) handleGetPipeline(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stages, err := s.store.ListStageDefs(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	hooks, _ := s.store.ListHooks(ctx)
	adFormats, _ := s.store.ListAdFormats(ctx)
	axes, _ := s.store.ListVariantAxes(ctx)
	adapters, _ := s.store.ListAdapters(ctx)
	capabilities, _ := s.store.ListCapabilities(ctx)
	channels, _ := s.store.ListChannels(ctx)
	kits, _ := s.store.ListProductionKits(ctx)
	captionKits, _ := s.store.ListCaptionKits(ctx)
	styleDimensions, _ := s.store.ListStyleDimensions(ctx, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"schema": "vrooli.video.pipeline-snapshot/v1",
		"stages": stages, "hooks": hooks, "ad_formats": adFormats, "variant_axes": axes, "adapters": adapters,
		"capabilities": capabilities, "channels": channels, "kits": kits, "caption_kits": captionKits,
		"style_dimensions": styleDimensions,
	})
}

func (s *Server) handleListHooks(w http.ResponseWriter, r *http.Request) {
	hooks, err := s.store.ListHooks(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": hooks, "total": len(hooks)})
}

func (s *Server) handleListAdFormats(w http.ResponseWriter, r *http.Request) {
	formats, err := s.store.ListAdFormats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	q := r.URL.Query()
	family := q.Get("family")
	medium := q.Get("medium")
	funnel := q.Get("funnel")
	grade := q.Get("evidence_grade")
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if family != "" || medium != "" || funnel != "" || grade != "" || search != "" {
		filtered := make([]store.AdFormatRecord, 0, len(formats))
		for _, f := range formats {
			if family != "" && f.Family != family {
				continue
			}
			if funnel != "" && f.Funnel != funnel {
				continue
			}
			if grade != "" && f.EvidenceGrade != grade {
				continue
			}
			if medium != "" && !containsString(f.Medium, medium) {
				continue
			}
			if search != "" {
				hay := strings.ToLower(f.ID + " " + f.Name + " " + f.Description + " " + f.UseWhen + " " + f.Family)
				if !strings.Contains(hay, search) {
					continue
				}
			}
			filtered = append(filtered, f)
		}
		formats = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": formats, "total": len(formats)})
}

func (s *Server) handleGetAdFormat(w http.ResponseWriter, r *http.Request) {
	f, err := s.store.GetAdFormat(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "ad format not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) handleListAdapters(w http.ResponseWriter, r *http.Request) {
	adapters, err := s.store.ListAdapters(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	kind := r.URL.Query().Get("kind")
	status := r.URL.Query().Get("status")
	if kind != "" || status != "" {
		filtered := make([]store.AdapterRecord, 0, len(adapters))
		for _, a := range adapters {
			if kind != "" && a.Kind != kind {
				continue
			}
			if status != "" && a.Status != status {
				continue
			}
			filtered = append(filtered, a)
		}
		adapters = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": adapters, "total": len(adapters)})
}

func (s *Server) handleGetAdapter(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetAdapter(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "adapter not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleListCapabilities(w http.ResponseWriter, r *http.Request) {
	capabilities, err := s.store.ListCapabilities(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": capabilities, "total": len(capabilities)})
}

func (s *Server) handleGetCapability(w http.ResponseWriter, r *http.Request) {
	capability, err := s.store.GetCapability(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "capability not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, capability)
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.store.ListChannels(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" {
		filtered := make([]map[string]any, 0, len(channels))
		for _, channel := range channels {
			if mapString(channel, "kind") == kind {
				filtered = append(filtered, channel)
			}
		}
		channels = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": channels, "total": len(channels)})
}

func (s *Server) handleGetChannel(w http.ResponseWriter, r *http.Request) {
	channel, err := s.store.GetChannel(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "channel not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, channel)
}

func (s *Server) handleListProductionKits(w http.ResponseWriter, r *http.Request) {
	kits, err := s.store.ListProductionKits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" {
		filtered := make([]map[string]any, 0, len(kits))
		for _, kit := range kits {
			if mapString(kit, "kind") == kind {
				filtered = append(filtered, kit)
			}
		}
		kits = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": kits, "total": len(kits)})
}

func (s *Server) handleGetProductionKit(w http.ResponseWriter, r *http.Request) {
	kit, err := s.store.GetProductionKit(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production kit not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, kit)
}

func mapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprint(v)
	}
	return ""
}

func styleSignature(card map[string]any) string {
	if key := mapString(card, "style_key"); key != "" {
		return key
	}
	return mapString(card, "format") + "|" + mapString(card, "primary_aesthetic") + "|" + mapString(card, "hook_archetype")
}

func dimensionKey(card map[string]any, field string) string {
	if nested, ok := card[field].(map[string]any); ok {
		return mapString(nested, "id")
	}
	return mapString(card, field)
}

func styleKeyFor(in map[string]any) string {
	parts := []string{
		mapString(in, "format"),
		mapString(in, "primary_aesthetic"),
		mapString(in, "hook_archetype"),
		mapString(in, "story_device"),
		mapString(in, "text_kit"),
		mapString(in, "palette_system"),
		mapString(in, "type_treatment"),
		mapString(in, "motion_language"),
		mapString(in, "sound_palette"),
	}
	if nested, ok := in["story_device"].(map[string]any); ok {
		parts[3] = mapString(nested, "id")
	}
	for i, field := range []string{"text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette"} {
		if nested, ok := in[field].(map[string]any); ok {
			parts[i+4] = mapString(nested, "id")
		}
	}
	return strings.Join(parts, "|")
}

func dimensionCardMap(rec store.StyleDimensionRecord) map[string]any {
	if len(rec.Payload) > 0 {
		out := map[string]any{}
		for k, v := range rec.Payload {
			out[k] = v
		}
		if mapString(out, "id") == "" {
			out["id"] = rec.ID
		}
		if mapString(out, "name") == "" {
			out["name"] = rec.Name
		}
		return out
	}
	return map[string]any{
		"id": rec.ID, "name": rec.Name, "description": rec.Description,
		"guidance": rec.Guidance, "mechanism": rec.Mechanism, "suits": rec.Suits,
	}
}

func dimensionCompatible(rec store.StyleDimensionRecord, category string) bool {
	if category == "" || len(rec.Suits) == 0 {
		return true
	}
	return containsString(rec.Suits, category)
}

func chooseDimension(entries []store.StyleDimensionRecord, category, pinnedID string, rng *rand.Rand, label string) (map[string]any, error) {
	if len(entries) == 0 {
		if pinnedID != "" {
			return nil, fmt.Errorf("cannot pin %s %q because no style dimensions are synced", label, pinnedID)
		}
		return nil, nil
	}
	if pinnedID != "" {
		for _, entry := range entries {
			if entry.ID == pinnedID {
				return dimensionCardMap(entry), nil
			}
		}
		return nil, fmt.Errorf("unknown %s %q", label, pinnedID)
	}
	pool := make([]store.StyleDimensionRecord, 0, len(entries))
	for _, entry := range entries {
		if dimensionCompatible(entry, category) {
			pool = append(pool, entry)
		}
	}
	if len(pool) == 0 {
		pool = entries
	}
	return dimensionCardMap(pool[rng.Intn(len(pool))]), nil
}

func hookPool(hooks []store.HookRecord, formatKey, category string) []store.HookRecord {
	matching := make([]store.HookRecord, 0, len(hooks))
	for _, hook := range hooks {
		if containsString(hook.UseFor, formatKey) || containsString(hook.UseFor, category) {
			matching = append(matching, hook)
		}
	}
	if len(matching) > 0 {
		return matching
	}
	return hooks
}

type styleOptions struct {
	hooks      []store.HookRecord
	dimensions map[string][]store.StyleDimensionRecord
}

func (s *Server) loadStyleOptions(ctx context.Context) (styleOptions, error) {
	hooks, err := s.store.ListHooks(ctx)
	if err != nil {
		return styleOptions{}, err
	}
	all, err := s.store.ListStyleDimensions(ctx, "")
	if err != nil {
		return styleOptions{}, err
	}
	dims := map[string][]store.StyleDimensionRecord{}
	for _, entry := range all {
		dims[entry.Kind] = append(dims[entry.Kind], entry)
	}
	return styleOptions{hooks: hooks, dimensions: dims}, nil
}

func (s *Server) pickStyleCard(ctx context.Context, category, formatKey string, seed int64, pins map[string]any, campaign, excludeID string) (map[string]any, error) {
	return s.pickStyleCardWithUsed(ctx, category, formatKey, seed, pins, campaign, excludeID, nil)
}

func (s *Server) pickStyleCardWithUsed(ctx context.Context, category, formatKey string, seed int64, pins map[string]any, campaign, excludeID string, extraUsed map[string]bool) (map[string]any, error) {
	if seed == 0 {
		seed = 1
	}
	if pins == nil {
		pins = map[string]any{}
	}
	if pinnedCategory := mapString(pins, "category"); pinnedCategory != "" && category == "" {
		category = pinnedCategory
	}
	if pinnedFormat := mapString(pins, "format"); pinnedFormat != "" && formatKey == "" {
		formatKey = pinnedFormat
	}
	options, err := s.loadStyleOptions(ctx)
	if err != nil {
		return nil, err
	}
	hookList := options.hooks
	pinnedHook := mapString(pins, "hook_archetype")
	if pinnedHook == "" {
		pinnedHook = mapString(pins, "hook")
	}
	if pinnedHook != "" && len(hookList) > 0 {
		found := false
		for _, h := range hookList {
			if h.ID == pinnedHook {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown hook_archetype %q", pinnedHook)
		}
	}
	for label, pinKey := range map[string]string{
		"story_device": "story_device", "text_kit": "text_kit", "palette_system": "palette_system",
		"type_treatment": "type_treatment", "motion_language": "motion_language", "sound_palette": "sound_palette",
	} {
		if pinned := mapString(pins, pinKey); pinned != "" {
			entries := options.dimensions[label]
			if len(entries) == 0 {
				return nil, fmt.Errorf("cannot pin %s %q because no style dimensions are synced", label, pinned)
			}
			found := false
			for _, entry := range entries {
				if entry.ID == pinned {
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("unknown %s %q", label, pinned)
			}
		}
	}
	var formats []store.FormatRecord
	if formatKey != "" {
		f, err := s.store.GetFormat(ctx, formatKey)
		if err != nil {
			return nil, fmt.Errorf("format %q not found", formatKey)
		}
		formats = []store.FormatRecord{f}
	} else {
		all, err := s.store.ListFormats(ctx)
		if err != nil {
			return nil, err
		}
		for _, f := range all {
			if f.Status != "active" {
				continue
			}
			if category != "" && f.Category != category {
				continue
			}
			formats = append(formats, f)
		}
	}
	if len(formats) == 0 {
		return nil, fmt.Errorf("no active formats match category %q", category)
	}
	used := map[string]bool{}
	for sig := range extraUsed {
		used[sig] = true
	}
	if campaign != "" {
		cards, _ := s.store.ListCampaignStyleCards(ctx, campaign, excludeID)
		for _, card := range cards {
			used[styleSignature(card)] = true
		}
	}
	pinnedAesthetic := mapString(pins, "aesthetic")
	if pinnedAesthetic == "" {
		pinnedAesthetic = mapString(pins, "primary_aesthetic")
	}
	pinnedSecondary := mapString(pins, "secondary_aesthetic")
	conflicts := []string{}
	var card map[string]any
	build := func(drawSeed int64) (map[string]any, error) {
		rng := rand.New(rand.NewSource(drawSeed))
		chosen := formats[rng.Intn(len(formats))]
		rec, _ := chosen.Record.(map[string]any)
		aesthetics := stringSlice(rec["design_aesthetics"])
		primary := ""
		if len(aesthetics) > 0 {
			if pinnedAesthetic != "" && containsString(aesthetics, pinnedAesthetic) {
				primary = pinnedAesthetic
			} else {
				primary = aesthetics[rng.Intn(len(aesthetics))]
			}
		}
		secondary := ""
		secondaryPool := []string{}
		for _, aesthetic := range aesthetics {
			if aesthetic != primary {
				secondaryPool = append(secondaryPool, aesthetic)
			}
		}
		if pinnedSecondary != "" && containsString(aesthetics, pinnedSecondary) {
			secondary = pinnedSecondary
		} else if len(secondaryPool) > 0 {
			secondary = secondaryPool[rng.Intn(len(secondaryPool))]
		}
		hook := pinnedHook
		if hook == "" {
			pool := hookPool(hookList, chosen.Key, chosen.Category)
			if len(pool) > 0 {
				hook = pool[rng.Intn(len(pool))].ID
			}
		}
		aspect := ""
		if ratios := stringSlice(rec["aspect_ratios"]); len(ratios) > 0 {
			if pinned := mapString(pins, "aspect_ratio"); pinned != "" && containsString(ratios, pinned) {
				aspect = pinned
			} else {
				aspect = ratios[rng.Intn(len(ratios))]
			}
		}
		channel := ""
		if channels := stringSlice(rec["channels"]); len(channels) > 0 {
			if pinned := mapString(pins, "channel"); pinned != "" && containsString(channels, pinned) {
				channel = pinned
			} else {
				channel = channels[rng.Intn(len(channels))]
			}
		}
		candidate := map[string]any{
			"schema": "vrooli.video.style-card/v1", "format": chosen.Key, "category": chosen.Category,
			"name": chosen.Name, "seed": seed, "draw_seed": drawSeed, "source_record": chosen.SourcePath,
			"primary_aesthetic": primary, "secondary_aesthetic": secondary,
			"hook_archetype": hook, "campaign": campaign, "pins": pins,
			"aspect_ratio": aspect, "channel": channel,
		}
		for _, k := range []string{
			"description", "promise", "runtime_seconds", "hook", "structure",
			"visual_grammar", "typography", "motion", "sound", "design_aesthetics", "quality_rules",
			"technologies", "skills", "disclosure", "sources", "evidence_grade", "status",
		} {
			if v, ok := rec[k]; ok {
				candidate[k] = v
			}
		}
		for _, kind := range []string{"story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette"} {
			pinKey := kind
			if kind == "story_device" {
				pinKey = "story_device"
			}
			value, derr := chooseDimension(options.dimensions[kind], chosen.Category, mapString(pins, pinKey), rng, kind)
			if derr != nil {
				return nil, derr
			}
			if value != nil {
				candidate[kind] = value
			}
		}
		candidate["style_key"] = styleKeyFor(candidate)
		storyName := ""
		if story, ok := candidate["story_device"].(map[string]any); ok {
			storyName = mapString(story, "name")
		}
		direction := chosen.Name
		if primary != "" {
			direction += " · " + primary
		}
		if storyName != "" {
			direction += " · " + storyName
		}
		candidate["direction_name"] = direction
		return candidate, nil
	}
	for attempt := 0; attempt < 32; attempt++ {
		drawSeed := seed + int64(attempt)
		candidate, berr := build(drawSeed)
		if berr != nil {
			return nil, berr
		}
		sig := styleSignature(candidate)
		if len(used) > 0 && used[sig] {
			conflicts = append(conflicts, sig)
			continue
		}
		if campaign != "" || extraUsed != nil {
			candidate["diversity"] = map[string]any{
				"campaign": campaign, "conflicts_avoided": len(conflicts), "unique_signature": true,
			}
		}
		card = candidate
		break
	}
	if card == nil {
		// All candidate draws collided; keep a deterministic card but mark the conflict honestly.
		drawSeed := seed + int64(len(conflicts))
		candidate, berr := build(drawSeed)
		if berr != nil {
			return nil, berr
		}
		candidate["diversity"] = map[string]any{
			"campaign": campaign, "conflict": true, "signature": styleSignature(candidate),
			"note": "every candidate collided with an active production in this campaign; change campaign, format or pins",
		}
		card = candidate
	}
	return card, nil
}

func stringSlice(value any) []string {
	arr, ok := value.([]any)
	if !ok {
		if list, ok := value.([]string); ok {
			return list
		}
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func productionContext(p store.Production, artifact map[string]any) map[string]any {
	return map[string]any{
		"production": map[string]any{
			"id": p.ID, "title": p.Title, "summary": p.Summary, "campaign": p.Campaign, "product": p.Product,
			"category": p.Category, "lane": p.Lane, "format_key": p.FormatKey, "ad_format": p.AdFormat,
			"hook_archetype": p.HookArchetype, "objective": p.Objective, "audience": p.Audience,
			"offer": p.Offer, "success_metric": p.SuccessMetric, "status": p.Status, "stage": p.Stage, "seed": p.Seed,
			"plan": p.Plan,
		},
		"brief":      p.Brief,
		"style_card": p.StyleCard,
		"plan":       p.Plan,
		"artifact":   artifact,
	}
}

func lookupPath(root map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var current any = root
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		next, ok := m[part]
		if !ok || next == nil {
			return nil, false
		}
		current = next
	}
	switch v := current.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return nil, false
		}
	case []any:
		if len(v) == 0 {
			return nil, false
		}
	case map[string]any:
		if len(v) == 0 {
			return nil, false
		}
	}
	return current, true
}

type gateCheckResult struct {
	Type    string   `json:"type"`
	Path    string   `json:"path,omitempty"`
	OK      bool     `json:"ok"`
	Message string   `json:"message,omitempty"`
	Details []string `json:"details,omitempty"`
}

func asFloat64(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func mapAtPath(root map[string]any, path string) (map[string]any, bool) {
	value, ok := lookupPath(root, path)
	if !ok {
		return nil, false
	}
	m, ok := value.(map[string]any)
	return m, ok
}

func checkMessage(chk store.StageCheck, fallback string) string {
	if strings.TrimSpace(chk.Message) != "" {
		return chk.Message
	}
	return fallback
}

func failedFloorResults(m map[string]any) []string {
	rawResults, ok := m["results"].([]any)
	if !ok {
		return nil
	}
	failed := []string{}
	for _, raw := range rawResults {
		result, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if mapString(result, "verdict") == "fail" {
			rule := mapString(result, "rule_id")
			if rule == "" {
				rule = mapString(result, "rule")
			}
			message := mapString(result, "message")
			if rule != "" && message != "" {
				failed = append(failed, rule+": "+message)
			} else if rule != "" {
				failed = append(failed, rule)
			} else if message != "" {
				failed = append(failed, message)
			}
		}
	}
	return failed
}

func reportPasses(m map[string]any) (bool, []string) {
	failed := failedFloorResults(m)
	if v, ok := m["ok"].(bool); ok {
		return v && len(failed) == 0, failed
	}
	if v, ok := m["passed"].(bool); ok {
		return v && len(failed) == 0, failed
	}
	if status := mapString(m, "status"); status != "" {
		ok := status == "pass" || status == "passed" || status == "ok" || status == "success"
		return ok && len(failed) == 0, failed
	}
	if _, hasResults := m["results"]; hasResults {
		return len(failed) == 0, failed
	}
	return false, failed
}

func isFlagship(context map[string]any) bool {
	for _, path := range []string{"production.plan.flagship", "plan.flagship"} {
		if v, ok := lookupPath(context, path); ok {
			if b, ok := v.(bool); ok && b {
				return true
			}
		}
	}
	for _, path := range []string{"production.plan.profile", "plan.profile"} {
		if v, ok := lookupPath(context, path); ok {
			if s, ok := v.(string); ok && strings.EqualFold(strings.TrimSpace(s), "flagship") {
				return true
			}
		}
	}
	return false
}

func (s *Server) runStageCheck(ctx context.Context, chk store.StageCheck, context map[string]any, p store.Production) gateCheckResult {
	result := gateCheckResult{Type: chk.Type, Path: chk.Path}
	switch chk.Type {
	case "report_ok":
		m, ok := mapAtPath(context, chk.Path)
		if !ok {
			result.Message = checkMessage(chk, "required report is missing at "+chk.Path)
			return result
		}
		passed, failed := reportPasses(m)
		result.OK = passed
		if !passed {
			result.Message = checkMessage(chk, "report did not pass")
			result.Details = failed
		}
		return result
	case "floor_report":
		m, ok := mapAtPath(context, chk.Path)
		if !ok {
			result.Message = checkMessage(chk, "required floor report is missing at "+chk.Path)
			return result
		}
		if _, hasResults := m["results"]; !hasResults {
			if nested, nestedOK := mapAtPath(m, "floor_report"); nestedOK {
				m = nested
			}
		}
		if _, hasResults := m["results"]; !hasResults {
			result.Message = checkMessage(chk, "floor report has no results list at "+chk.Path)
			return result
		}
		failed := failedFloorResults(m)
		result.OK = len(failed) == 0
		if !result.OK {
			result.Message = checkMessage(chk, "floor report contains failed rules")
			result.Details = failed
		}
		return result
	case "review_record":
		versionPath := chk.VersionPath
		if versionPath == "" {
			versionPath = "artifact.review.version_id"
		}
		ratingPath := chk.RatingPath
		if ratingPath == "" {
			ratingPath = "artifact.review.operator_rating"
		}
		decisionPath := chk.DecisionPath
		if decisionPath == "" {
			decisionPath = "artifact.review.decision"
		}
		versionID := ""
		if raw, ok := lookupPath(context, versionPath); ok {
			versionID, _ = raw.(string)
		}
		rating := 0.0
		ratingOK := false
		if raw, ok := lookupPath(context, ratingPath); ok {
			rating, ratingOK = asFloat64(raw)
		}
		decision := ""
		if raw, ok := lookupPath(context, decisionPath); ok {
			decision, _ = raw.(string)
		}
		if strings.TrimSpace(versionID) == "" || !ratingOK || strings.TrimSpace(decision) == "" {
			result.Message = checkMessage(chk, "exact-version review requires version_id, operator_rating and decision")
			return result
		}
		minRating := 9.5
		if chk.MinRating != nil {
			minRating = *chk.MinRating
		}
		allowed := chk.AllowedDecisions
		if len(allowed) == 0 {
			allowed = []string{"publish_as_is", "publishable"}
		}
		flagship := isFlagship(context)
		if flagship {
			minRating = 10
			allowed = []string{"publish_as_is"}
			if chk.FlagshipMinRating != nil {
				minRating = *chk.FlagshipMinRating
			}
			if len(chk.FlagshipDecisions) > 0 {
				allowed = chk.FlagshipDecisions
			}
		}
		issues := []string{}
		if rating < minRating {
			issues = append(issues, fmt.Sprintf("operator_rating %.2f is below required %.2f", rating, minRating))
		}
		if !containsString(allowed, decision) {
			issues = append(issues, fmt.Sprintf("decision %q is not in %s", decision, strings.Join(allowed, ", ")))
		}
		verdicts, err := s.store.Verdicts(ctx)
		if err != nil {
			result.Message = "could not read operator reviews"
			result.Details = []string{err.Error()}
			return result
		}
		current := verdicts[versionID]
		owner, err := s.store.ProductionOwner(ctx, current.WorkID, versionID, current.Digest)
		if err != nil || owner != p.ID {
			issues = append(issues, fmt.Sprintf("version %q is not a master of this production", versionID))
		}
		if n := current.Score(); n == nil || *n-rating > 0.001 || rating-*n > 0.001 || current.Decision != decision || current.Blocked {
			issues = append(issues, fmt.Sprintf("version %q has no matching exact-version review for rating %.2f / %s", versionID, rating, decision))
		}
		result.OK = len(issues) == 0
		if !result.OK {
			result.Message = checkMessage(chk, "exact-version operator review does not satisfy the gate")
			result.Details = issues
		}
		return result
	default:
		result.Message = fmt.Sprintf("unsupported stage check type %q", chk.Type)
		return result
	}
}

func stageGate(ctx context.Context, s *Server, def store.StageDef, p store.Production, artifact map[string]any) map[string]any {
	context := productionContext(p, artifact)
	missing := []string{}
	issues := []string{}
	for _, path := range def.Required {
		if _, ok := lookupPath(context, path); !ok {
			missing = append(missing, path)
			issues = append(issues, "missing "+path)
		}
	}
	checkResults := make([]gateCheckResult, 0, len(def.Checks))
	allChecksPass := true
	if s.quality != nil {
		flags, flagErr := s.quality.UnresolvedFlags(ctx, "production", p.ID)
		if flagErr == nil && len(flags) > 0 {
			allChecksPass = false
			ids := make([]string, 0, len(flags))
			for _, flag := range flags {
				ids = append(ids, mapString(flag, "id")+":"+mapString(flag, "target_title"))
			}
			issues = append(issues, fmt.Sprintf("%d open quality flag(s) target this production from related findings: %s", len(flags), strings.Join(ids, ", ")))
		}
		if def.ID == "review" {
			if raw, ok := lookupPath(context, "artifact.review.version_id"); ok {
				versionID := asString(raw)
				if versionID != "" {
					if findings, findErr := s.quality.BlockingFindingsForVersion(ctx, versionID); findErr == nil && len(findings) > 0 {
						allChecksPass = false
						ids := make([]string, 0, len(findings))
						for _, finding := range findings {
							ids = append(ids, mapString(finding, "id")+":"+mapString(finding, "severity"))
						}
						issues = append(issues, fmt.Sprintf("%d open blocker/high finding(s) on the reviewed version: %s", len(findings), strings.Join(ids, ", ")))
					}
				}
			}
		}
	}
	for _, chk := range def.Checks {
		result := s.runStageCheck(ctx, chk, context, p)
		checkResults = append(checkResults, result)
		if !result.OK {
			allChecksPass = false
			detail := result.Message
			if len(result.Details) > 0 {
				detail += ": " + strings.Join(result.Details, "; ")
			}
			issues = append(issues, detail)
		}
	}
	return map[string]any{
		"ok": len(missing) == 0 && allChecksPass, "required": def.Required, "missing": missing,
		"checks": checkResults, "issues": issues,
		"gate": def.Gate, "stage": def.ID, "checked_at": time.Now().UTC().Format(time.RFC3339),
	}
}

func (s *Server) handleCreateProduction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID            string         `json:"id"`
		Title         string         `json:"title"`
		Summary       string         `json:"summary"`
		Campaign      string         `json:"campaign"`
		Product       string         `json:"product"`
		Category      string         `json:"category"`
		Lane          string         `json:"lane"`
		FormatKey     string         `json:"format_key"`
		AdFormat      string         `json:"ad_format"`
		HookArchetype string         `json:"hook_archetype"`
		Objective     string         `json:"objective"`
		Audience      string         `json:"audience"`
		Offer         string         `json:"offer"`
		SuccessMetric string         `json:"success_metric"`
		Seed          int64          `json:"seed"`
		Pins          map[string]any `json:"pins"`
		Brief         map[string]any `json:"brief"`
		Plan          map[string]any `json:"plan"`
		Posture       string         `json:"posture"`
		Guidance      map[string]any `json:"guidance"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeError(w, http.StatusBadRequest, "title_required", "title is required")
		return
	}
	id := body.ID
	if id == "" {
		id = slugify(body.Title)
	}
	ctx := r.Context()
	if _, err := s.store.GetProduction(ctx, id); err == nil {
		writeError(w, http.StatusConflict, "exists", "a production with that id already exists")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	if body.AdFormat != "" {
		if _, err := s.store.GetAdFormat(ctx, body.AdFormat); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "unknown_ad_format", "ad_format is not in the synced ad-format registry")
			return
		}
	}
	seed := body.Seed
	if seed == 0 {
		seed = 1
	}
	pins := body.Pins
	if pins == nil {
		pins = map[string]any{}
	}
	if body.HookArchetype != "" {
		pins["hook_archetype"] = body.HookArchetype
	}
	styleCard := map[string]any{}
	if body.FormatKey != "" || body.Category != "" || len(pins) > 0 {
		card, err := s.pickStyleCard(ctx, body.Category, body.FormatKey, seed, pins, body.Campaign, "")
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "style_pick_failed", err.Error())
			return
		}
		styleCard = card
		if body.FormatKey == "" {
			body.FormatKey = mapString(card, "format")
		}
		if body.HookArchetype == "" {
			body.HookArchetype = mapString(card, "hook_archetype")
		}
	}
	if body.Brief == nil {
		body.Brief = map[string]any{}
	}
	for key, val := range map[string]string{
		"title": body.Title, "summary": body.Summary, "product": body.Product, "objective": body.Objective,
		"audience": body.Audience, "offer": body.Offer, "success_metric": body.SuccessMetric,
	} {
		if val != "" && body.Brief[key] == nil {
			body.Brief[key] = val
		}
	}
	if body.Plan == nil {
		body.Plan = map[string]any{}
	}
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	posture, guidance, err := s.quality.BuildGuidance(ctx, nil, body.Guidance, body.Posture, body.FormatKey)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	created, err := s.store.CreateProduction(ctx, store.Production{
		ID: id, Title: body.Title, Summary: body.Summary, Campaign: body.Campaign, Product: body.Product,
		Category: body.Category, Lane: body.Lane, FormatKey: body.FormatKey, AdFormat: body.AdFormat,
		HookArchetype: body.HookArchetype, Objective: body.Objective, Audience: body.Audience, Offer: body.Offer,
		SuccessMetric: body.SuccessMetric, Status: "active", Stage: "brief", Seed: seed,
		Posture: posture, Guidance: guidance,
		StyleCard: styleCard, Brief: body.Brief, Plan: body.Plan,
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListProductions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := 100, 0
	if v := q.Get("limit"); v != "" {
		_, _ = fmt.Sscanf(v, "%d", &limit)
	}
	if v := q.Get("offset"); v != "" {
		_, _ = fmt.Sscanf(v, "%d", &offset)
	}
	items, total, err := s.store.ListProductions(r.Context(), q.Get("campaign"), q.Get("status"), q.Get("lane"),
		q.Get("format"), q.Get("stage"), q.Get("q"), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

func (s *Server) handleGetProduction(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetProduction(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// Omission keeps previous pins. An explicit map, including an empty one,
// replaces them. A prior random hook must not silently turn into a pin.
func redrawPins(p *store.Production, pins map[string]any) map[string]any {
	if pins != nil {
		return pins
	}
	out := map[string]any{}
	previous, _ := p.StyleCard["pins"].(map[string]any)
	for k, v := range previous {
		out[k] = v
	}
	if hook := p.ChosenHook(); hook != "" && (p.AutomaticStyle() || previous["hook_archetype"] != nil) {
		out["hook_archetype"] = hook
	}
	return out
}

func replaceStyle(p *store.Production, card map[string]any) {
	p.StyleCard = card
	delete(p.Plan, "selected_direction")
	delete(p.Plan, "selected_direction_role")
}

func (s *Server) handleUpdateProduction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	current, err := s.store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var body struct {
		Title         *string        `json:"title"`
		Summary       *string        `json:"summary"`
		Campaign      *string        `json:"campaign"`
		Product       *string        `json:"product"`
		Category      *string        `json:"category"`
		Lane          *string        `json:"lane"`
		FormatKey     *string        `json:"format_key"`
		AdFormat      *string        `json:"ad_format"`
		HookArchetype *string        `json:"hook_archetype"`
		Objective     *string        `json:"objective"`
		Audience      *string        `json:"audience"`
		Offer         *string        `json:"offer"`
		SuccessMetric *string        `json:"success_metric"`
		Status        *string        `json:"status"`
		Stage         *string        `json:"stage"`
		Seed          *int64         `json:"seed"`
		Pins          map[string]any `json:"pins"`
		Brief         map[string]any `json:"brief"`
		Plan          map[string]any `json:"plan"`
		StyleCard     map[string]any `json:"style_card"`
		Posture       *string        `json:"posture"`
		Guidance      map[string]any `json:"guidance"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	apply := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	apply(&current.Title, body.Title)
	apply(&current.Summary, body.Summary)
	apply(&current.Campaign, body.Campaign)
	apply(&current.Product, body.Product)
	apply(&current.Category, body.Category)
	apply(&current.Lane, body.Lane)
	apply(&current.FormatKey, body.FormatKey)
	apply(&current.AdFormat, body.AdFormat)
	apply(&current.HookArchetype, body.HookArchetype)
	apply(&current.Objective, body.Objective)
	apply(&current.Audience, body.Audience)
	apply(&current.Offer, body.Offer)
	apply(&current.SuccessMetric, body.SuccessMetric)
	apply(&current.Status, body.Status)
	apply(&current.Stage, body.Stage)
	if body.Seed != nil {
		current.Seed = *body.Seed
	}
	if body.Brief != nil {
		if current.Brief == nil {
			current.Brief = map[string]any{}
		}
		for k, v := range body.Brief {
			current.Brief[k] = v
		}
	}
	if body.Plan != nil {
		if current.Plan == nil {
			current.Plan = map[string]any{}
		}
		for k, v := range body.Plan {
			current.Plan[k] = v
		}
	}
	if body.Posture != nil || body.Guidance != nil {
		if s.quality == nil {
			writeQualityError(w, s.qualityUnavailable())
			return
		}
		postureInput := ""
		if body.Posture != nil {
			postureInput = *body.Posture
		}
		if body.Guidance != nil && postureInput == "" {
			postureInput = mapString(body.Guidance, "posture")
		}
		posture, guidance, gerr := s.quality.BuildGuidance(ctx, current.Guidance, body.Guidance, postureInput, current.FormatKey)
		if gerr != nil {
			writeQualityError(w, gerr)
			return
		}
		current.Posture = posture
		current.Guidance = guidance
	}
	if body.StyleCard != nil {
		current.StyleCard = body.StyleCard
	} else if (body.FormatKey != nil && *body.FormatKey != "") || body.Pins != nil {
		pins := redrawPins(&current, body.Pins)
		if body.HookArchetype != nil {
			pins["hook_archetype"] = current.HookArchetype
		}
		card, err := s.pickStyleCard(ctx, current.Category, current.FormatKey, current.Seed, pins, current.Campaign, current.ID)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "style_pick_failed", err.Error())
			return
		}
		replaceStyle(&current, card)
		if body.FormatKey == nil || *body.FormatKey == "" {
			current.FormatKey = mapString(card, "format")
		}
		if body.HookArchetype == nil && mapString(card, "hook_archetype") != "" {
			current.HookArchetype = mapString(card, "hook_archetype")
		}
	}
	updated, err := s.store.UpdateProduction(ctx, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handlePickProductionFormat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	current, err := s.store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var body struct {
		Seed      int64          `json:"seed"`
		FormatKey string         `json:"format_key"`
		Category  string         `json:"category"`
		Pins      map[string]any `json:"pins"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if body.Seed == 0 {
		body.Seed = current.Seed
	}
	pins := redrawPins(&current, body.Pins)
	if body.FormatKey != "" {
		pins["format"] = body.FormatKey
	}
	category := body.Category
	if category == "" {
		category = current.Category
	}
	card, err := s.pickStyleCard(ctx, category, body.FormatKey, body.Seed, pins, current.Campaign, current.ID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "style_pick_failed", err.Error())
		return
	}
	current.Seed = body.Seed
	replaceStyle(&current, card)
	current.FormatKey = mapString(card, "format")
	if mapString(card, "hook_archetype") != "" {
		current.HookArchetype = mapString(card, "hook_archetype")
	}
	updated, err := s.store.UpdateProduction(ctx, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func directionAxes(card map[string]any) map[string]string {
	return map[string]string{
		"format":          mapString(card, "format"),
		"aesthetic":       mapString(card, "primary_aesthetic"),
		"hook":            mapString(card, "hook_archetype"),
		"story_device":    dimensionKey(card, "story_device"),
		"text_kit":        dimensionKey(card, "text_kit"),
		"palette_system":  dimensionKey(card, "palette_system"),
		"type_treatment":  dimensionKey(card, "type_treatment"),
		"motion_language": dimensionKey(card, "motion_language"),
		"sound_palette":   dimensionKey(card, "sound_palette"),
	}
}

func axisDifferences(a, b map[string]string) int {
	diff := 0
	for key, value := range a {
		if b[key] != value {
			diff++
		}
	}
	return diff
}

func planDirections(plan map[string]any) []map[string]any {
	if plan == nil {
		return nil
	}
	raw, ok := plan["directions"]
	if !ok || raw == nil {
		return nil
	}
	switch list := raw.(type) {
	case []map[string]any:
		return list
	case []any:
		out := make([]map[string]any, 0, len(list))
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func (s *Server) handleGenerateDirections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	current, err := s.store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var body struct {
		Count     int            `json:"count"`
		Seed      int64          `json:"seed"`
		Category  string         `json:"category"`
		FormatKey string         `json:"format_key"`
		Pins      map[string]any `json:"pins"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	count := body.Count
	if count == 0 {
		count = 3
	}
	if count < 1 || count > 6 {
		writeError(w, http.StatusBadRequest, "invalid_count", "count must be between 1 and 6")
		return
	}
	seed := body.Seed
	if seed == 0 {
		seed = current.Seed
		if seed == 0 {
			seed = 1
		}
	}
	category := body.Category
	if category == "" {
		category = current.Category
	}
	// Directions deliberately span formats in the category when the caller does
	// not pin one: the three flagship options should be different films, not
	// three recolours of the same format. Pass format_key (or pins.format) to
	// keep one format and vary only the orthogonal style dimensions.
	pins := redrawPins(&current, body.Pins)
	formatKey := body.FormatKey
	if formatKey == "" {
		formatKey = mapString(pins, "format")
	}
	if formatKey != "" {
		pins["format"] = formatKey
	}
	used := map[string]bool{}
	var directions []map[string]any
	var previousAxes []map[string]string
	warnings := []string{}
	for i := 0; i < count; i++ {
		var chosen map[string]any
		bestDiff := -1
		var best map[string]any
		var lastErr error
		for attempt := 0; attempt < 48; attempt++ {
			candidateSeed := seed + int64(i*1009) + int64(attempt*17)
			candidate, perr := s.pickStyleCardWithUsed(ctx, category, formatKey, candidateSeed, pins, current.Campaign, current.ID, used)
			if perr != nil {
				lastErr = perr
				break
			}
			sig := styleSignature(candidate)
			if used[sig] {
				continue
			}
			axes := directionAxes(candidate)
			minDiff := len(axes)
			for _, prev := range previousAxes {
				if diff := axisDifferences(axes, prev); diff < minDiff {
					minDiff = diff
				}
			}
			if minDiff > bestDiff {
				bestDiff = minDiff
				best = candidate
			}
			if minDiff >= 3 || len(previousAxes) == 0 {
				chosen = candidate
				break
			}
		}
		if chosen == nil {
			if best != nil {
				chosen = best
				warnings = append(warnings, fmt.Sprintf("direction %d differs on %d core axes from an earlier direction; loosen pins for wider contrast", i+1, bestDiff))
			} else {
				if lastErr != nil {
					writeError(w, http.StatusUnprocessableEntity, "style_pick_failed", lastErr.Error())
				} else {
					writeError(w, http.StatusConflict, "directions_exhausted", "could not generate a unique direction with the current pins/registries")
				}
				return
			}
		}
		sig := styleSignature(chosen)
		used[sig] = true
		role := "contrast"
		if i == 0 {
			role = "anchor"
		}
		if i == count-1 {
			role = "bold"
		}
		if count == 1 {
			role = "anchor"
		}
		chosen["direction_role"] = role
		chosen["bold"] = role == "bold"
		chosen["direction_index"] = i
		axes := directionAxes(chosen)
		chosen["distinctness"] = map[string]any{
			"axes": axes, "minimum_axis_differences": bestDiff, "style_key": sig,
		}
		if role == "bold" {
			chosen["direction_note"] = "Deliberately bold direction: push the format's boldest allowed aesthetic/type/motion contrast while keeping brand marks, claims and disclosure fixed."
		}
		directions = append(directions, chosen)
		previousAxes = append(previousAxes, axes)
	}
	if current.Plan == nil {
		current.Plan = map[string]any{}
	}
	flat := make([]any, 0, len(directions))
	for _, d := range directions {
		flat = append(flat, d)
	}
	current.Plan["directions"] = flat
	current.Plan["directions_seed"] = seed
	current.Plan["directions_count"] = count
	updated, err := s.store.UpdateProduction(ctx, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"production": updated, "directions": directions, "seed": seed,
		"count": count, "warnings": warnings,
	})
}

func (s *Server) handleSelectDirection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	current, err := s.store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var body struct {
		Index int `json:"index"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	directions := planDirections(current.Plan)
	if body.Index < 0 || body.Index >= len(directions) {
		writeError(w, http.StatusNotFound, "direction_not_found", fmt.Sprintf("direction index %d is not in the generated set (%d available)", body.Index, len(directions)))
		return
	}
	chosen := directions[body.Index]
	if current.Plan == nil {
		current.Plan = map[string]any{}
	}
	current.StyleCard = chosen
	current.FormatKey = mapString(chosen, "format")
	if cat := mapString(chosen, "category"); cat != "" {
		current.Category = cat
	}
	current.HookArchetype = mapString(chosen, "hook_archetype")
	current.Plan["selected_direction"] = body.Index
	current.Plan["selected_direction_role"] = mapString(chosen, "direction_role")
	updated, err := s.store.UpdateProduction(ctx, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"production": updated, "direction": chosen, "index": body.Index})
}

func (s *Server) handleProductionStageUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := s.store.GetProduction(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	stageID := r.PathValue("stage")
	defs, err := s.store.ListStageDefs(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var def *store.StageDef
	stageIndex := -1
	for i := range defs {
		if defs[i].ID == stageID {
			def = &defs[i]
			stageIndex = i
			break
		}
	}
	if def == nil {
		writeError(w, http.StatusNotFound, "unknown_stage", "stage is not in the synced pipeline")
		return
	}
	var body struct {
		Artifact map[string]any `json:"artifact"`
		Status   string         `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	var existing *store.ProductionStage
	for i := range p.Stages {
		if p.Stages[i].Stage == stageID {
			existing = &p.Stages[i]
			break
		}
	}
	artifact := map[string]any{}
	if existing != nil {
		for k, v := range existing.Artifact {
			artifact[k] = v
		}
	}
	for k, v := range body.Artifact {
		artifact[k] = v
	}
	gate := stageGate(ctx, s, *def, p, artifact)
	status := body.Status
	if status == "" {
		if gate["ok"] == true {
			status = "passed"
		} else {
			status = "blocked"
		}
	}
	if status == "passed" && gate["ok"] != true {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": map[string]any{"code": "gate_blocked", "message": "stage gate is missing required fields"},
			"gate":  gate,
		})
		return
	}
	if status != "pending" && status != "in_progress" && status != "passed" && status != "blocked" {
		writeError(w, http.StatusBadRequest, "invalid_status", "status must be pending, in_progress, passed or blocked")
		return
	}
	updatedStage, err := s.store.UpdateProductionStage(ctx, p.ID, stageID, status, artifact, gate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	if status == "passed" && p.Stage == stageID && stageIndex >= 0 && stageIndex+1 < len(defs) {
		next := defs[stageIndex+1]
		p.Stage = next.ID
		if _, err := s.store.UpdateProductionStage(ctx, p.ID, next.ID, "in_progress", map[string]any{}, map[string]any{}); err != nil {
			writeError(w, http.StatusInternalServerError, "advance_failed", err.Error())
			return
		}
		updated, err := s.store.UpdateProduction(ctx, p)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "advance_failed", err.Error())
			return
		}
		p = updated
	}
	writeJSON(w, http.StatusOK, map[string]any{"production": p, "stage": updatedStage, "gate": gate})
}

func (s *Server) handleListProductionVariants(w http.ResponseWriter, r *http.Request) {
	variants, err := s.store.ListVariants(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": variants, "total": len(variants)})
}

func (s *Server) handleCreateProductionVariant(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, err := s.store.GetProduction(ctx, r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var body struct {
		Axis    string         `json:"axis"`
		Value   string         `json:"value"`
		Notes   string         `json:"notes"`
		Status  string         `json:"status"`
		Outcome map[string]any `json:"outcome"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if body.Axis == "" || body.Value == "" {
		writeError(w, http.StatusBadRequest, "axis_value_required", "axis and value are required")
		return
	}
	axis, err := s.store.GetVariantAxis(ctx, body.Axis)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnprocessableEntity, "unknown_axis", "axis is not in the synced variant-axis registry")
		return
	}
	if !containsString(axis.Values, body.Value) {
		writeError(w, http.StatusUnprocessableEntity, "invalid_value", fmt.Sprintf("value %q is not allowed for axis %q", body.Value, body.Axis))
		return
	}
	created, err := s.store.CreateVariant(ctx, store.ProductionVariant{
		ProductionID: r.PathValue("id"), Axis: body.Axis, Value: body.Value, Notes: body.Notes, Status: body.Status, Outcome: body.Outcome,
	})
	if err != nil {
		writeError(w, http.StatusConflict, "create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleGenerateVariants(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	productionID := r.PathValue("id")
	if _, err := s.store.GetProduction(ctx, productionID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "production not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	var body struct {
		Axes []string `json:"axes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(body.Axes) == 0 {
		body.Axes = []string{"hook"}
	}
	existing, err := s.store.ListVariants(ctx, productionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	seen := map[string]bool{}
	for _, v := range existing {
		seen[v.Axis+"|"+v.Value] = true
	}
	created := []store.ProductionVariant{}
	skipped := []map[string]string{}
	for _, axisID := range body.Axes {
		axis, err := s.store.GetVariantAxis(ctx, axisID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnprocessableEntity, "unknown_axis", fmt.Sprintf("axis %q is not synced", axisID))
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
			return
		}
		for _, value := range axis.Values {
			key := axis.ID + "|" + value
			if seen[key] {
				skipped = append(skipped, map[string]string{"axis": axis.ID, "value": value, "reason": "already exists"})
				continue
			}
			createdVariant, err := s.store.CreateVariant(ctx, store.ProductionVariant{
				ProductionID: productionID, Axis: axis.ID, Value: value,
				Notes:  fmt.Sprintf("planned variant from axis %s; change one axis at a time and record measured outcomes", axis.ID),
				Status: "planned",
			})
			if err != nil {
				writeError(w, http.StatusInternalServerError, "generate_failed", err.Error())
				return
			}
			seen[key] = true
			created = append(created, createdVariant)
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": created, "skipped": skipped, "axes": body.Axes})
}

func (s *Server) handleUpdateVariant(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status  string         `json:"status"`
		Notes   string         `json:"notes"`
		Outcome map[string]any `json:"outcome"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	updated, err := s.store.UpdateVariant(r.Context(), r.PathValue("id"), body.Status, body.Notes, body.Outcome)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "variant not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

type kitSummary struct {
	FormatKey     string   `json:"format_key"`
	Name          string   `json:"name"`
	Category      string   `json:"category"`
	Status        string   `json:"status"`
	Description   string   `json:"description"`
	EvidenceGrade string   `json:"evidence_grade"`
	Technologies  []string `json:"technologies"`
	Aesthetics    []string `json:"design_aesthetics"`
	ProofCount    int      `json:"proof_count"`
	ProofStatus   string   `json:"proof_status"`
	OutcomeCount  int      `json:"outcome_count"`
}

// Read the whole slate in one query. An exercise and a production are
// different populations. The showcase page owns evidence for exercises.
type proofByFormat map[string][]map[string]any

func (s *Server) formatEvidence(ctx context.Context) (proofByFormat, error) {
	verdicts, err := s.store.Verdicts(ctx)
	if err != nil {
		return nil, err
	}
	proof := proofByFormat{}
	for _, v := range verdicts {
		if !v.Approved() || v.Scope != "project" || v.Purpose == "supporting" || v.Purpose == "showcase" {
			continue
		}
		proof[v.Format] = append(proof[v.Format], map[string]any{
			"work_id": v.WorkID, "title": v.Title, "version_id": v.VersionID, "rating": v.Score(),
			"decision": v.Decision, "feedback": v.Feedback, "reviewed_at": v.ReviewedAt,
		})
	}
	for _, list := range proof {
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if a["reviewed_at"] == b["reviewed_at"] {
				return a["version_id"].(string) < b["version_id"].(string)
			}
			return a["reviewed_at"].(string) > b["reviewed_at"].(string)
		})
	}
	return proof, nil
}
func (proof proofByFormat) status(format string) (int, string) {
	if count := len(proof[format]); count > 0 {
		return count, "proven"
	}
	return 0, "incubating"
}

func (s *Server) handleListOutcomes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	outcomes, err := s.store.ListOutcomes(r.Context(), q.Get("format"), q.Get("campaign"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": outcomes, "total": len(outcomes),
		"note": "Reported measurements on produced or published variants. Check source, window and denominator before comparing.",
	})
}

func (s *Server) handleListKits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	formats, err := s.store.ListFormats(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	proof, err := s.formatEvidence(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "proof_failed", err.Error())
		return
	}
	outcomes, err := s.store.ListOutcomes(ctx, "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "outcomes_failed", err.Error())
		return
	}
	counts := map[string]int{}
	for _, row := range outcomes {
		counts[row.FormatKey]++
	}
	items := []kitSummary{}
	for _, f := range formats {
		rec, _ := f.Record.(map[string]any)
		proofCount, proofStatus := proof.status(f.Key)
		items = append(items, kitSummary{
			FormatKey: f.Key, Name: f.Name, Category: f.Category, Status: f.Status,
			Description: mapString(rec, "description"), EvidenceGrade: mapString(rec, "evidence_grade"),
			Technologies: stringSlice(rec["technologies"]), Aesthetics: stringSlice(rec["design_aesthetics"]),
			ProofCount: proofCount, ProofStatus: proofStatus, OutcomeCount: counts[f.Key],
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) buildKit(ctx context.Context, key string) (map[string]any, error) {
	format, err := s.store.GetFormat(ctx, key)
	if err != nil {
		return nil, err
	}
	rec, _ := format.Record.(map[string]any)
	hooks, _ := s.store.ListHooks(ctx)
	axes, _ := s.store.ListVariantAxes(ctx)
	adFormats, _ := s.store.ListAdFormats(ctx)
	byFormat, err := s.formatEvidence(ctx)
	if err != nil {
		return nil, err
	}
	proof := byFormat[key]
	if proof == nil {
		proof = []map[string]any{}
	}
	outcomes, err := s.store.ListOutcomes(ctx, key, "")
	if err != nil {
		return nil, err
	}
	_, proofStatus := byFormat.status(key)
	status := "pending"
	if len(proof) > 0 {
		status = "proven"
	}
	return map[string]any{
		"schema":     "vrooli.video.kit/v1",
		"format_key": format.Key, "name": format.Name, "category": format.Category, "status": format.Status,
		"proof_status": proofStatus, "outcome_count": len(outcomes),
		"description": mapString(rec, "description"), "promise": mapString(rec, "promise"),
		"record":       rec,
		"hooks":        hooks,
		"ad_formats":   adFormats,
		"variant_axes": axes,
		"proof":        map[string]any{"status": status, "films": proof, "requirement": "exact-version operator rating >= 9.5 with publish_as_is/publishable decision; flagship work requires 10/10 and publish_as_is"},
		"outcomes":     map[string]any{"count": len(outcomes), "items": outcomes, "note": "Reported measurements from produced or published variants. Verify the source independently."},
		"honesty_note": "A review applies to one cut. Variant measurements are self-reported and do not establish causation.",
	}, nil
}

func (s *Server) handleGetKit(w http.ResponseWriter, r *http.Request) {
	kit, err := s.buildKit(r.Context(), r.PathValue("key"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "format not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, kit)
}

func renderKitPage(kit map[string]any) string {
	rec, _ := kit["record"].(map[string]any)
	var b strings.Builder
	esc := html.EscapeString
	b.WriteString("<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>")
	b.WriteString(esc(fmt.Sprint(kit["name"])) + " — Vrooli Video Kit</title><style>")
	b.WriteString("body{margin:0;background:#0b0d12;color:#e7ebf3;font-family:Inter,system-ui,sans-serif;line-height:1.55}main{max-width:940px;margin:0 auto;padding:32px 22px 80px}h1{font-size:32px;margin:8px 0 4px}h2{font-size:18px;margin:34px 0 10px;color:#c7d2ea}.kicker{color:#7c9cff;text-transform:uppercase;letter-spacing:.12em;font-size:12px}.pill{display:inline-block;padding:3px 9px;border:1px solid #2c3548;border-radius:999px;color:#9fb0cf;font-size:12px;margin:2px 4px 2px 0}.panel{background:#121620;border:1px solid #252c3b;border-radius:14px;padding:16px 18px;margin:12px 0}code{background:#171c28;padding:1px 5px;border-radius:5px}.muted{color:#8f9bb3}li{margin:6px 0}.proof-proven{color:#59d4b0}.proof-pending{color:#ffbf69}</style></head><body><main>")
	b.WriteString("<div class=\"kicker\">Vrooli Video Kit</div><h1>" + esc(fmt.Sprint(kit["name"])) + "</h1>")
	b.WriteString("<div><span class=\"pill\">" + esc(fmt.Sprint(kit["category"])) + "</span><span class=\"pill\">" + esc(fmt.Sprint(kit["status"])) + "</span><span class=\"pill\">" + esc(fmt.Sprint(kit["format_key"])) + "</span></div>")
	b.WriteString("<p>" + esc(fmt.Sprint(kit["description"])) + "</p>")
	b.WriteString("<div class=\"panel\"><strong>Promise:</strong> " + esc(fmt.Sprint(kit["promise"])) + "</div>")
	if structures, ok := rec["structure"].([]any); ok && len(structures) > 0 {
		b.WriteString("<h2>Structure</h2><ol>")
		for _, raw := range structures {
			if beat, ok := raw.(map[string]any); ok {
				b.WriteString("<li><strong>" + esc(fmt.Sprint(beat["role"])) + "</strong> — " + esc(fmt.Sprint(beat["guidance"])) + "</li>")
			}
		}
		b.WriteString("</ol>")
	}
	if hooks, ok := kit["hooks"].([]store.HookRecord); ok && len(hooks) > 0 {
		b.WriteString("<h2>Hook mechanics to remix</h2><div class=\"panel\"><ul>")
		for _, h := range hooks {
			b.WriteString("<li><strong>" + esc(h.Name) + "</strong> — " + esc(h.Template) + " <span class=\"muted\">(" + esc(h.Mechanism) + ")</span></li>")
		}
		b.WriteString("</ul></div>")
	}
	if axes, ok := kit["variant_axes"].([]store.VariantAxis); ok && len(axes) > 0 {
		b.WriteString("<h2>Variant axes</h2><div class=\"panel\"><ul>")
		for _, a := range axes {
			b.WriteString("<li><strong>" + esc(a.Name) + "</strong>: " + esc(strings.Join(a.Values, ", ")) + "</li>")
		}
		b.WriteString("</ul></div>")
	}
	if adFormats, ok := kit["ad_formats"].([]store.AdFormatRecord); ok && len(adFormats) > 0 {
		b.WriteString("<h2>Ad-format library (" + fmt.Sprint(len(adFormats)) + " formats)</h2><div class=\"panel\">")
		b.WriteString("<p class=\"muted\">Measured figures are directional winner-selected samples from the cited research corpus, not guarantees. Confirm brand claims, rights and platform policy before use.</p>")
		byFamily := map[string][]store.AdFormatRecord{}
		familyOrder := []string{}
		for _, f := range adFormats {
			if _, seen := byFamily[f.Family]; !seen {
				familyOrder = append(familyOrder, f.Family)
			}
			byFamily[f.Family] = append(byFamily[f.Family], f)
		}
		for _, fam := range familyOrder {
			b.WriteString("<details style=\"margin:10px 0\"><summary><strong>" + esc(fam) + "</strong> — " + fmt.Sprint(len(byFamily[fam])) + " formats</summary><ul>")
			for _, f := range byFamily[fam] {
				b.WriteString("<li><strong>" + esc(f.Name) + "</strong> <code>" + esc(f.ID) + "</code> — " + esc(f.Description))
				if f.Evidence != "" {
					b.WriteString(" <span class=\"muted\">" + esc(f.Evidence) + "</span>")
				}
				if f.UseWhen != "" {
					b.WriteString(" <span class=\"muted\">Use when: " + esc(f.UseWhen) + "</span>")
				}
				if f.PolicyNote != "" {
					b.WriteString(" <span class=\"proof-pending\">Policy: " + esc(f.PolicyNote) + "</span>")
				}
				b.WriteString("</li>")
			}
			b.WriteString("</ul></details>")
		}
		b.WriteString("</div>")
	}
	if proof, ok := kit["proof"].(map[string]any); ok {
		status := fmt.Sprint(proof["status"])
		cls := "proof-pending"
		if status == "proven" {
			cls = "proof-proven"
		}
		b.WriteString("<h2>Proof</h2><div class=\"panel\"><span class=\"" + cls + "\">" + esc(status) + "</span><p class=\"muted\">" + esc(fmt.Sprint(proof["requirement"])) + "</p>")
		if films, ok := proof["films"].([]map[string]any); ok && len(films) > 0 {
			b.WriteString("<ul>")
			for _, f := range films {
				b.WriteString("<li>" + esc(fmt.Sprint(f["title"])) + " — " + esc(fmt.Sprint(f["rating"])) + "/10 (" + esc(fmt.Sprint(f["decision"])) + ")</li>")
			}
			b.WriteString("</ul>")
		} else {
			b.WriteString("<p>No operator-rated proof film has been attached to this format yet.</p>")
		}
		b.WriteString("</div>")
	}
	if outcomes, ok := kit["outcomes"].(map[string]any); ok {
		if items, ok := outcomes["items"].([]store.OutcomeRecord); ok && len(items) > 0 {
			b.WriteString("<h2>Measured outcomes</h2><div class=\"panel\"><ul>")
			for _, item := range items {
				names := make([]string, 0, len(item.Outcome))
				for key := range item.Outcome {
					names = append(names, key)
				}
				b.WriteString("<li><strong>" + esc(item.ProductionTitle) + "</strong> — " + esc(item.Axis) + " = " + esc(item.Value) + " <span class=\"muted\">" + esc(strings.Join(names, ", ")) + "</span></li>")
			}
			b.WriteString("</ul><p class=\"muted\">" + esc(fmt.Sprint(outcomes["note"])) + "</p></div>")
		}
	}
	b.WriteString("<p class=\"muted\">" + esc(fmt.Sprint(kit["honesty_note"])) + "</p>")
	b.WriteString("<p class=\"muted\">Source format record: <code>" + esc(fmt.Sprint(kit["format_key"])) + "</code> · JSON: <code>/api/v1/kits/" + esc(fmt.Sprint(kit["format_key"])) + "</code></p>")
	b.WriteString("</main></body></html>")
	return b.String()
}

func (s *Server) handleKitPage(w http.ResponseWriter, r *http.Request) {
	kit, err := s.buildKit(r.Context(), r.PathValue("key"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(renderKitPage(kit)))
}
