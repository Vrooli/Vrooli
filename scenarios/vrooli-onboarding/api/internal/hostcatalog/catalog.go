// Package hostcatalog builds the optional Advanced host setup list from embedded
// tool and safeguard owners plus the manifest catalog's shared parts. It is a
// read model: it never installs, downloads or changes the host.
package hostcatalog

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/accounttool"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/hostreq"
	resourcecatalog "github.com/vrooli/vrooli/internal/resources/catalog"
	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// Test seams for the read model.
var (
	CatalogRoot      = installation.Catalog
	ListRequirements = hostcheck.List
	AccountToolReady = accounttool.Supported
	ResourceHealth   = func(ctx context.Context) (map[string]controlplane.ResourceHealth, error) {
		return doorsResourceHealth(ctx)
	}
)

func List(ctx context.Context, target, query string, portable hostdomain.PortableCatalog) ([]hostdomain.CatalogItem, string, error) {
	items := make([]hostdomain.CatalogItem, 0, 192)
	notes := make([]string, 0, 2)

	tools, safeguards, reqErr := ListRequirements(ctx, target)
	if reqErr != nil {
		notes = append(notes, "Selected requirements could not be read; the embedded catalog is shown without their current states.")
	}
	toolReq := make(map[string]hostdomain.Requirement, len(tools))
	for _, item := range tools {
		toolReq[item.Name] = item
	}
	safeguardReq := make(map[string]hostdomain.Requirement, len(safeguards))
	for _, item := range safeguards {
		safeguardReq[item.Name] = item
	}

	embeddedTools, err := hostreq.EmbeddedTools()
	if err != nil {
		return nil, "", fmt.Errorf("read embedded tool catalog: %w", err)
	}
	for _, tool := range embeddedTools {
		items = append(items, toolItem(tool, toolReq[tool.Name]))
	}
	items = append(items, portableItem(portable))

	embeddedSafeguards, err := hostreq.EmbeddedSafeguards()
	if err != nil {
		return nil, "", fmt.Errorf("read embedded safeguard catalog: %w", err)
	}
	for _, safeguard := range embeddedSafeguards {
		items = append(items, safeguardItem(safeguard, safeguardReq[safeguard.Name]))
	}

	root, rootErr := CatalogRoot()
	if rootErr != nil {
		notes = append(notes, "The shared-parts catalog is unavailable, so shared parts are not listed.")
	} else {
		resourceRows, resourceNote := resourceItems(ctx, root)
		items = append(items, resourceRows...)
		if resourceNote != "" {
			notes = append(notes, resourceNote)
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		if kindRank(items[i].Kind) != kindRank(items[j].Kind) {
			return kindRank(items[i].Kind) < kindRank(items[j].Kind)
		}
		return items[i].ID < items[j].ID
	})
	query = strings.ToLower(strings.TrimSpace(query))
	if query != "" {
		filtered := items[:0]
		for _, item := range items {
			if catalogMatch(item, query) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	return items, strings.Join(notes, " "), nil
}

func kindRank(kind string) int {
	switch kind {
	case "tool":
		return 0
	case "resource":
		return 1
	case "safeguard":
		return 2
	default:
		return 3
	}
}

func catalogMatch(item hostdomain.CatalogItem, query string) bool {
	fields := []string{item.ID, item.Name, item.PlainName, item.PlainLine, item.Description, item.Reason, item.Notes}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

func toolItem(tool hostreq.CatalogTool, req hostdomain.Requirement) hostdomain.CatalogItem {
	item := hostdomain.CatalogItem{
		ID: "tool:" + tool.Name, Kind: "tool", Name: tool.Name,
		Description: tool.Description, Notes: tool.Notes,
		Privilege: tool.Privilege, Bundling: tool.Bundling,
		Platforms: tool.Platforms, Source: "embedded_tool",
		State: "deferred", StateDetail: "Optional tool; Vrooli has not been asked to use it on this computer.",
		CostNote:      "Cost is not known here.",
		Actionability: "Reference only. Advanced setup does not install system tools.",
	}
	if tool.Name == "ffmpeg" {
		item.Actionability = "System FFmpeg is managed by your operating system. Portable FFmpeg is listed separately where supported."
	}
	if req.Name != "" {
		item = mergeRequirement(item, req)
		if !strings.HasPrefix(item.Actionability, "System FFmpeg") {
			item.Actionability = "Reviewed by setup and readiness. No change is offered here."
		}
	}
	if item.State == "" {
		item.State = "not_known"
	}
	if AccountToolReady(tool.Name) {
		item.Operations = append(item.Operations, "account_tool")
		item.Actionability = "Optional account-only copy in your own folder. Review the typed plan, then apply only with explicit approval; nothing is added to PATH or the system."
		item.CostNote = "Open the reviewed plan to measure the download and disk cost."
	}
	return item
}

func mergeRequirement(item hostdomain.CatalogItem, req hostdomain.Requirement) hostdomain.CatalogItem {
	if req.Description != "" {
		item.Description = req.Description
	}
	if req.PlainName != "" {
		item.PlainName = req.PlainName
	}
	if req.PlainLine != "" {
		item.PlainLine = req.PlainLine
	}
	if req.Reason != "" {
		item.Reason = req.Reason
	}
	if req.Notes != "" {
		item.Notes = req.Notes
	}
	item.Required = req.Required
	item.Selected = req.Status == "required" || req.Status == "opted_in"
	item.Risk = req.Risk
	if req.Privilege != "" {
		item.Privilege = req.Privilege
	}
	if req.Bundling != "" {
		item.Bundling = req.Bundling
	}
	if len(req.Platforms) > 0 {
		item.Platforms = req.Platforms
	}
	item.ConfigSchema = req.ConfigSchema
	item.Config = req.Config
	item.State = stateFromDisposition(req.Disposition)
	if item.State == "" {
		item.State = stateFromDisposition(req.Status)
	}
	item.StateDetail = req.Detail
	item.Remediation = req.Remediation
	return item
}

func stateFromDisposition(value string) string {
	switch value {
	case "ready":
		return "ready"
	case "missing":
		return "missing"
	case "permission_denied":
		return "permission_denied"
	case "content_mismatch":
		return "content_mismatch"
	case "deferred":
		return "deferred"
	case "unsupported":
		return "unsupported"
	case "not_applicable":
		return "not_applicable"
	case hostcheck.NotKnown:
		return "not_known"
	case "required", "opted_in":
		return "not_known"
	case "optional":
		return "deferred"
	default:
		return ""
	}
}

func safeguardItem(safeguard hostreq.EmbeddedSafeguard, req hostdomain.Requirement) hostdomain.CatalogItem {
	item := hostdomain.CatalogItem{
		ID: "safeguard:" + safeguard.Name, Kind: "safeguard", Name: safeguard.Name,
		PlainName: safeguard.PlainName, PlainLine: safeguard.PlainLine,
		Description: safeguard.Description, Notes: safeguard.Notes,
		Risk: safeguard.Risk, Privilege: safeguard.Privilege, Bundling: safeguard.Bundling,
		Platforms: safeguard.Platforms, ConfigSchema: safeguard.Config,
		Source: "embedded_safeguard",
		State:  "deferred", StateDetail: "Optional safeguard; Vrooli has not been asked to apply it on this computer.",
		CostNote:      "Cost is not known here. Safeguards are applied only through setup and readiness.",
		Actionability: "Safeguards are applied through setup and readiness. This list offers no change for this safeguard.",
	}
	if req.Name != "" {
		item = mergeRequirement(item, req)
		if len(hostcheck.ConfigFields(req.ConfigSchema)) > 0 {
			item.Operations = []string{"safeguard_config"}
			item.Actionability = "Settings can be changed with the existing reviewed safeguard configuration path."
		} else {
			item.Actionability = "Setup and readiness own this safeguard. No change is offered here."
		}
	}
	if item.State == "" {
		item.State = "not_known"
	}
	return item
}

func portableItem(portable hostdomain.PortableCatalog) hostdomain.CatalogItem {
	// The owner reports platform support; a fixture may set it explicitly.
	supported := portable.Supported
	item := hostdomain.CatalogItem{
		ID: "portable_ffmpeg", Kind: "tool", Name: "portable_ffmpeg",
		PlainName:   "FFmpeg and FFprobe",
		PlainLine:   "An optional private copy of FFmpeg and FFprobe in your own folder. Nothing is added to PATH or the system.",
		Description: "Optional user-only FFmpeg 9.1 and FFprobe from a pinned Gyan essentials build. Vrooli keeps the license beside the binaries and never changes PATH or the registry.",
		Notes:       "Reviewed change with explicit approval; existing system installs are preserved.",
		Risk:        "low", Privilege: "user", Bundling: "optional",
		Platforms: []string{"windows"}, Source: "portable_media",
		State:         "not_applicable",
		StateDetail:   "Portable FFmpeg is available for Windows x64 in this release.",
		CostNote:      "Cost is not known here. Open the reviewed plan to measure the download and disk cost before applying.",
		Actionability: "Portable FFmpeg is available for Windows x64 in this release. No change is offered on this computer.",
	}
	if !supported {
		return item
	}
	item.CostNote = "Open the reviewed plan to measure the download and disk cost."
	state := portable.State
	if state == "" {
		state = "not_known"
	}
	item.State = state
	item.StateDetail = portable.Detail
	item.Remediation = portable.Remediation
	item.Operations = []string{"portable_media"}
	switch state {
	case "ready":
		item.Actionability = "Verified copy in your own folder. Review or recheck it here."
	case "content_mismatch", "unsupported":
		item.Actionability = "Existing folder differs from the approved copy. Vrooli will not overwrite or adopt it."
	default:
		item.Actionability = "Review the typed plan, then apply only with explicit approval and recheck."
	}
	if portable.CostKnown {
		item.CostKnown = true
		item.DownloadBytes = portable.DownloadBytes
		item.InstallBytes = portable.InstallBytes
		item.CostNote = portable.CostNote
	}
	return item
}

func resourceItems(ctx context.Context, root string) ([]hostdomain.CatalogItem, string) {
	service := resourcecatalog.New(root)
	names, namesErr := service.ManifestNames()
	if namesErr != nil {
		return nil, "Shared parts could not be read completely; only readable rows are listed."
	}
	if len(names) == 0 {
		return nil, "Shared parts are not present in this installation's catalog."
	}
	report, err := service.DiscoverManifestAnatomy(resourcecatalog.DiscoverOptions{})
	if err != nil {
		return nil, "Shared parts could not be read completely; only readable rows are listed."
	}
	state, stateErr := installation.LoadSettings(ctx)
	var models []installation.App
	var closure installation.Closure
	if stateErr == nil {
		var appsErr, closureErr error
		models, appsErr = installation.AppsFor(root, state)
		if appsErr == nil {
			closure, closureErr = installation.ClosureOf(root, models, state)
		}
		if appsErr != nil || closureErr != nil {
			stateErr = fmt.Errorf("read selected shared parts")
		}
	}
	health, healthErr := ResourceHealth(ctx)

	items := make([]hostdomain.CatalogItem, 0, len(report.Items))
	for _, anatomy := range report.Items {
		item := hostdomain.CatalogItem{
			ID: "resource:" + anatomy.ResourceID, Kind: "resource", Name: anatomy.ResourceID,
			PlainName: anatomy.PlainName, Description: anatomy.Description,
			Privilege: anatomy.Privilege, Bundling: anatomy.Bundling,
			Platforms: []string{}, Source: "catalog_resource",
			State: "not_known", StateDetail: "Not checked. Vrooli has not observed this shared part.",
			Actionability: "Managed through the library and readiness. No change is offered here.",
		}
		if item.PlainName == "" {
			item.PlainName = anatomy.DisplayName
		}
		if item.PlainName == "" {
			item.PlainName = anatomy.ResourceID
		}
		if anatomy.Requirements.DiskMB > 0 {
			item.CostKnown = true
			item.InstallBytes = uint64(math.Round(anatomy.Requirements.DiskMB * 1024 * 1024))
		}
		if item.CostKnown {
			item.CostNote = "Declares at least " + humanBytes(item.InstallBytes) + " of disk"
			if anatomy.Requirements.RAMMB > 0 {
				item.CostNote += " and " + strconv.FormatFloat(anatomy.Requirements.RAMMB, 'f', -1, 64) + " MB of memory"
			}
			item.CostNote += ". Download cost is not known here."
		} else {
			item.CostNote = "No declared download or disk cost here."
		}

		member, selected := resourceMember(closure, anatomy.ResourceID)
		item.Selected = selected
		item.Required = selected && member.Required
		switch {
		case stateErr != nil:
			item.StateDetail = "Not checked. Vrooli could not read the current setup."
		case !selected:
			item.StateDetail = "Not checked. Not part of the current setup."
		case healthErr != nil:
			item.StateDetail = "Not checked. No recent shared-part health was read."
		default:
			item.State, item.StateDetail, item.Remediation = resourceState(anatomy.ResourceID, member, state, health)
		}
		items = append(items, item)
	}
	note := ""
	if len(report.Failures) > 0 {
		note = "Some shared parts have no valid manifest and are not listed."
	}
	return items, note
}

func resourceMember(closure installation.Closure, name string) (installation.Member, bool) {
	for _, member := range closure.Resources {
		if member.Name == name {
			return member, true
		}
	}
	return installation.Member{}, false
}

func resourceState(name string, member installation.Member, settings installation.Settings, health map[string]controlplane.ResourceHealth) (string, string, string) {
	if member.MissingManifest {
		return "not_known", "Not checked. The catalog has no manifest for this shared part.", "Repair the installation and check again."
	}
	if enabled := settings.Resources[name].Enabled; enabled != nil && !*enabled {
		return "not_known", "Turned off in settings. Whether it is installed was not checked.", "Turn it on through the library to use it."
	}
	observation, seen := health[name]
	if !seen {
		return "not_known", "Not checked. No recent health observation exists.", "Check Readiness after the next health check."
	}
	switch observation.State {
	case controlplane.StateRunning:
		if observation.Degraded {
			return "not_known", "It answered, but its latest health check reported a problem.", "Check its status on this computer."
		}
		return "ready", "Answered its latest health check.", ""
	case controlplane.StateNotInstalled:
		return "missing", "The latest health check reported it is not installed.", "Install it on this computer and retry."
	case controlplane.StateStopped:
		return "not_known", "The latest health check reported it is stopped.", "Start it on this computer and retry."
	case controlplane.StateTrouble:
		return "not_known", "The latest health check reported a problem.", "Check its status on this computer and retry."
	default:
		return "not_known", "Not checked. The latest health state is unknown.", "Check Readiness after the next health check."
	}
}

func humanBytes(bytes uint64) string {
	const megabyte = 1024 * 1024
	if bytes >= megabyte {
		if bytes%megabyte == 0 {
			return strconv.FormatUint(bytes/megabyte, 10) + " MB"
		}
		return fmt.Sprintf("%.1f MB", float64(bytes)/float64(megabyte))
	}
	return strconv.FormatUint(bytes, 10) + " bytes"
}
