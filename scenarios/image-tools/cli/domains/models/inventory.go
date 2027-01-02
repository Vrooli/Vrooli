package models

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	adaptersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters"
	adaptersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters/adapters_v1connect"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"

	"image-tools/cli/domains/measures"
	"image-tools/cli/internal/rpc"
)

type inventoryArtifact struct {
	Kind               string   `json:"kind"`
	ID                 string   `json:"id"`
	Path               string   `json:"path"`
	FilesystemIdentity string   `json:"filesystem_identity,omitempty"`
	Installed          bool     `json:"installed"`
	Enabled            bool     `json:"enabled,omitempty"`
	Readiness          string   `json:"readiness,omitempty"`
	InstallIdentity    string   `json:"install_identity,omitempty"`
	InstalledAt        string   `json:"installed_at,omitempty"`
	RecordedBytes      uint64   `json:"recorded_bytes"`
	ApparentBytes      uint64   `json:"apparent_bytes"`
	AllocatedBytes     uint64   `json:"allocated_bytes"`
	AllocatedKnown     bool     `json:"allocated_known"`
	UniqueFileCount    int      `json:"unique_file_count"`
	SharedInodeRefs    int      `json:"shared_inode_refs"`
	SymlinkFiles       int      `json:"symlink_files"`
	DirectorySymlinks  int      `json:"directory_symlink_trees_excluded"`
	ExternalLinkBytes  uint64   `json:"external_symlink_target_bytes"`
	ExternalLinkPaths  []string `json:"external_symlink_targets,omitempty"`
	LastSuccessfulUse  string   `json:"last_successful_use,omitempty"`
	SuccessfulUseState string   `json:"successful_use_state"`
	SuccessfulJobs     int64    `json:"successful_jobs,omitempty"`
	LastOperation      string   `json:"last_operation,omitempty"`
	LastTier           string   `json:"last_tier,omitempty"`
	Finding            string   `json:"finding,omitempty"`
}

type inventoryTotals struct {
	ArtifactCount            int    `json:"artifact_count"`
	InstalledCount           int    `json:"installed_count"`
	RecordedBytes            uint64 `json:"recorded_bytes"`
	PerArtifactApparentBytes uint64 `json:"per_artifact_apparent_bytes"`
	UniqueInodeAllocated     uint64 `json:"unique_inode_allocated_bytes"`
	AllocatedKnown           bool   `json:"allocated_known"`
	SharedInodeReferences    int    `json:"shared_inode_references"`
}

type inventoryReport struct {
	Scope                  string              `json:"scope"`
	RecordedBytesBasis     string              `json:"recorded_bytes_basis"`
	Totals                 inventoryTotals     `json:"totals"`
	Artifacts              []inventoryArtifact `json:"artifacts"`
	RepeatedFiles          []repeatedFileGroup `json:"repeated_files,omitempty"`
	DuplicateContentGroups [][]string          `json:"duplicate_content_identity_groups,omitempty"`
	Findings               []string            `json:"findings,omitempty"`
}

type inodeInfo struct {
	path      string
	stable    bool
	key       string
	allocated uint64
	known     bool
	info      os.FileInfo
}

func (h *handlers) inventory(ctx cliapp.RunContext) error {
	ctxRun := context.Background()
	modelsResp, err := rpc.Call("list models for storage inventory", h.client.ListModels, &modelsv1.ListModelsRequest{})
	if err != nil {
		return err
	}

	httpClient, baseURL := cliapp.NewConnectHTTPClient(h.core)
	adapterClient := adaptersconnect.NewAdaptersServiceClient(httpClient, baseURL)
	adaptersResp, err := rpc.Call("list adapters for storage inventory", adapterClient.ListAdapters, &adaptersv1.ListAdaptersRequest{})
	if err != nil {
		return err
	}
	usage, err := measures.QueryUsage(ctxRun, httpClient, baseURL, "")
	if err != nil {
		return err
	}
	usageByModel := make(map[string]measures.ModelUsage, len(usage))
	for _, record := range usage {
		usageByModel[record.ModelID] = record
	}
	doctor, err := rpc.Call("read model lifecycle for storage inventory", h.client.DoctorCatalog, &modelsv1.DoctorCatalogRequest{})
	if err != nil {
		return err
	}
	readiness := map[string]string{}
	for _, item := range doctor.Models {
		readiness[item.ModelId] = item.State.String()
	}

	report := inventoryReport{Scope: "installed Image Tools model/adapter roots plus detected Hugging Face caches; byte totals include regular files and file-symlink targets (not directory metadata or directory-symlink trees); artifact identity uses the install receipt checksum, and shared physical files are deduplicated by device/inode where available", RecordedBytesBasis: "InstallRecord.SizeBytes captured from the acquisition-time file tree; not a live size or safe reclaim amount", Artifacts: []inventoryArtifact{}}
	seen := map[string]inodeInfo{}
	identityRefs := map[string][]string{}
	report.collectReceipts(modelsResp.Models, adaptersResp.Adapters, usageByModel, readiness, seen, identityRefs)
	report.groupReceipts(identityRefs)
	if ctx.BoolFlag("duplicates") {
		report.findRepeatedFiles(seen, 16<<20)
	}
	report.scanCaches(seen)
	h.addStrays(&report)
	report.total(seen)
	return report.render(ctx)
}

func (report *inventoryReport) collectReceipts(models []*modelsv1.Model, adapters []*adaptersv1.Adapter, usageByModel map[string]measures.ModelUsage, readiness map[string]string, seen map[string]inodeInfo, identityRefs map[string][]string) {
	for _, model := range models {
		if !model.GetInstall().GetInstalled() {
			continue
		}
		item := inventoryArtifact{Kind: "model", ID: model.Id, Path: model.Install.Path, Installed: true, Enabled: model.Enabled, Readiness: readiness[model.Id], InstallIdentity: model.Install.Checksum, InstalledAt: model.Install.InstalledAt, RecordedBytes: model.Install.SizeBytes}
		if item.Readiness == "" || item.Readiness == "MODEL_LIFECYCLE_STATE_UNSPECIFIED" {
			item.Readiness = "unknown"
			report.Findings = append(report.Findings, fmt.Sprintf("model %s has no lifecycle receipt", model.Id))
		}
		if use, ok := usageByModel[model.Id]; ok {
			item.LastSuccessfulUse, item.LastOperation, item.LastTier = use.LastSuccessfulAt, use.LastOperation, use.LastTier
			item.SuccessfulUseState = "recorded"
			item.SuccessfulJobs = use.SuccessfulJobs
		} else {
			item.SuccessfulUseState = "unknown"
		}
		report.addReceipt(item, seen, identityRefs)
	}
	for _, adapter := range adapters {
		if !adapter.GetInstall().GetInstalled() {
			continue
		}
		item := inventoryArtifact{Kind: "adapter", ID: adapter.Id, Path: adapter.Install.Path, Installed: true, Enabled: adapter.Enabled, Readiness: fmt.Sprintf("ready=%t", adapter.Ready), InstallIdentity: adapter.Install.Checksum, InstalledAt: adapter.Install.InstalledAt, RecordedBytes: adapter.Install.SizeBytes}
		report.addReceipt(item, seen, identityRefs)
	}
}

func (report *inventoryReport) addReceipt(item inventoryArtifact, seen map[string]inodeInfo, identityRefs map[string][]string) {
	if err := inspectInventoryPath(&item, seen); err != nil {
		item.Finding = err.Error()
	}
	appendInventoryFindings(report, item)
	if item.RecordedBytes != item.ApparentBytes {
		report.Findings = append(report.Findings, fmt.Sprintf("%s %s recorded bytes %d differ from apparent bytes %d", item.Kind, item.ID, item.RecordedBytes, item.ApparentBytes))
	}
	if key := item.InstallIdentity; key != "" {
		identityRefs[key] = append(identityRefs[key], item.Kind+":"+item.ID)
	}
	report.Artifacts = append(report.Artifacts, item)
}

func (report *inventoryReport) groupReceipts(identityRefs map[string][]string) {
	for _, checksum := range slices.Sorted(maps.Keys(identityRefs)) {
		refs := identityRefs[checksum]
		if len(refs) > 1 {
			sort.Strings(refs)
			report.DuplicateContentGroups = append(report.DuplicateContentGroups, refs)
			report.Findings = append(report.Findings, fmt.Sprintf("install identity %s appears in %d artifact receipts; physical files are still counted by inode", checksum, len(refs)))
		}
	}
}

func (report *inventoryReport) scanCaches(seen map[string]inodeInfo) {
	for _, cachePath := range cacheRoots() {
		_, statErr := os.Lstat(cachePath)
		if os.IsNotExist(statErr) {
			continue
		}
		item := inventoryArtifact{Kind: "shared-cache", ID: "external-model-cache", Path: cachePath, Readiness: "shared-owner-attribution-unknown", Finding: "shared cache bytes are visible but not attributed solely to Image Tools"}
		if statErr != nil {
			item.Finding = statErr.Error()
		} else if err := inspectInventoryPath(&item, seen); err != nil {
			item.Finding = err.Error()
		}
		report.Artifacts = append(report.Artifacts, item)
	}
}

func (h *handlers) addStrays(report *inventoryReport) {
	// Bytes outside receipts (library default caches, untracked managed files)
	// are reported by `models strays`; surface their size here so an inventory
	// never reads clean while model bytes sit unmanaged.
	var strays strayReport
	if err := h.restDo(http.MethodGet, "/api/v1/models/strays", nil, &strays); err == nil {
		if strays.Totals.Stray > 0 {
			report.Findings = append(report.Findings, fmt.Sprintf("%s of model bytes sit outside install receipts (adoptable %s, reclaimable %s, other software's or unknown %s): run `image-tools models strays`", humanBytes(strays.Totals.Stray), humanBytes(strays.Totals.Adoptable), humanBytes(strays.Totals.Reclaim), humanBytes(strays.Totals.ReportOnly)))
		}
	} else {
		report.Findings = append(report.Findings, "stray model scan unavailable: "+err.Error())
	}
}

func (report *inventoryReport) total(seen map[string]inodeInfo) {
	report.Totals = inventoryTotals{ArtifactCount: len(report.Artifacts), AllocatedKnown: len(report.Artifacts) > 0}
	for _, a := range report.Artifacts {
		if a.Installed {
			report.Totals.InstalledCount++
		}
		report.Totals.RecordedBytes += a.RecordedBytes
		report.Totals.PerArtifactApparentBytes += a.ApparentBytes
		report.Totals.SharedInodeReferences += a.SharedInodeRefs
		report.Totals.AllocatedKnown = report.Totals.AllocatedKnown && a.AllocatedKnown
	}
	for _, file := range seen {
		if file.known {
			report.Totals.UniqueInodeAllocated += file.allocated
		} else {
			report.Totals.AllocatedKnown = false
		}
	}
}

func (report *inventoryReport) render(ctx cliapp.RunContext) error {
	if ctx.JSON() {
		return json.NewEncoder(ctx.Stdout()).Encode(report)
	}
	rows := make([]string, 0, len(report.Artifacts)+1)
	rows = append(rows, fmt.Sprintf("install-receipt=%d B, per-artifact apparent=%d B, cross-root unique allocated=%d B (known=%t), shared inode references=%d", report.Totals.RecordedBytes, report.Totals.PerArtifactApparentBytes, report.Totals.UniqueInodeAllocated, report.Totals.AllocatedKnown, report.Totals.SharedInodeReferences))
	for _, item := range report.Artifacts {
		use := "use unknown"
		if item.LastSuccessfulUse != "" {
			use = fmt.Sprintf("%d successful jobs; last %s (%s)", item.SuccessfulJobs, item.LastSuccessfulUse, item.LastOperation)
		}
		rows = append(rows, fmt.Sprintf("%s %s: lifecycle=%s install-receipt=%d B apparent=%d B allocated=%d B files=%d symlink-files=%d directory-symlink-trees-excluded=%d external-target-bytes=%d identity=%s; %s", item.Kind, item.ID, item.Readiness, item.RecordedBytes, item.ApparentBytes, item.AllocatedBytes, item.UniqueFileCount, item.SymlinkFiles, item.DirectorySymlinks, item.ExternalLinkBytes, identityLabel(item.InstallIdentity), use))
	}
	rows = append(rows, report.Findings...)
	return ctx.RenderList(cliapp.ListReport{Summary: []string{fmt.Sprintf("%d installed artifact(s) inventoried; absent usage remains unknown", report.Totals.InstalledCount)}, ResultsHeading: "Storage inventory", Results: rows})
}

func appendInventoryFindings(report *inventoryReport, item inventoryArtifact) {
	if item.Finding != "" {
		report.Findings = append(report.Findings, fmt.Sprintf("%s %s: %s", item.Kind, item.ID, item.Finding))
	}
	if item.ExternalLinkBytes > 0 {
		report.Findings = append(report.Findings, fmt.Sprintf("%s %s references %d B through external file symlinks; these bytes are shared-owner-attribution unknown and deduplicated by inode", item.Kind, item.ID, item.ExternalLinkBytes))
	}
	if item.DirectorySymlinks > 0 {
		report.Findings = append(report.Findings, fmt.Sprintf("%s %s has %d directory symlink tree(s) excluded from byte totals; allocated size is incomplete", item.Kind, item.ID, item.DirectorySymlinks))
	}
}

func inspectInventoryPath(item *inventoryArtifact, seen map[string]inodeInfo) error {
	if strings.TrimSpace(item.Path) == "" {
		return fmt.Errorf("install receipt has no path")
	}
	root, err := filepath.Abs(item.Path)
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", item.Path, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("stat %s: %w", root, err)
	}
	item.FilesystemIdentity = filesystemIdentity(info)
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file or directory", root)
	}
	scan := fileScan{item: item, root: root, local: map[string]bool{}, seen: seen}
	item.AllocatedKnown = true
	if !info.IsDir() {
		scan.record(root, info)
		return nil
	}
	if err := filepath.WalkDir(root, scan.visit); err != nil {
		item.AllocatedKnown = false
		return fmt.Errorf("walk %s: %w", root, err)
	}
	sort.Strings(item.ExternalLinkPaths)
	item.ExternalLinkPaths = slices.Compact(item.ExternalLinkPaths)
	return nil
}

type fileScan struct {
	item  *inventoryArtifact
	root  string
	local map[string]bool
	seen  map[string]inodeInfo
}

func (s *fileScan) visit(path string, entry fs.DirEntry, walkErr error) error {
	if walkErr != nil {
		return walkErr
	}
	if entry.IsDir() {
		return nil
	}
	if entry.Type()&os.ModeSymlink != 0 {
		return s.link(path)
	}
	info, err := entry.Info()
	if err == nil && info.Mode().IsRegular() {
		s.record(path, info)
	}
	return err
}

func (s *fileScan) link(path string) error {
	target, err := os.Stat(path)
	if err != nil {
		s.item.AllocatedKnown = false
		s.item.Finding = fmt.Sprintf("unreadable symlink target %s: %v", path, err)
		return nil
	}
	if target.IsDir() {
		s.item.DirectorySymlinks++
		s.item.AllocatedKnown = false
		return nil
	}
	if !target.Mode().IsRegular() {
		return nil
	}
	s.item.SymlinkFiles++
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("resolve file symlink %s: %w", path, err)
	}
	if rel, err := filepath.Rel(s.root, resolved); err != nil || !filepath.IsLocal(rel) {
		s.item.ExternalLinkPaths = append(s.item.ExternalLinkPaths, resolved)
		s.item.ExternalLinkBytes += uint64(max(int64(0), target.Size()))
	}
	s.record(path, target)
	return nil
}

func (s *fileScan) record(path string, info os.FileInfo) {
	inode := inodeFor(path, info)
	// Dev and Ino identify hard links in constant time. Only platforms without
	// these fields need the slower portable file-by-file comparison.
	if !inode.stable {
		if same := sameInodeKey(s.seen, info); same != "" {
			inode.key = same
		}
	}
	if s.local[inode.key] {
		return
	}
	s.local[inode.key] = true
	s.item.ApparentBytes += uint64(max(int64(0), info.Size()))
	s.item.UniqueFileCount++
	if prior, ok := s.seen[inode.key]; ok {
		s.item.SharedInodeRefs++
		inode = prior
	} else {
		s.seen[inode.key] = inode
	}
	s.item.AllocatedBytes += inode.allocated
	s.item.AllocatedKnown = s.item.AllocatedKnown && inode.known
}

func statField(info os.FileInfo, field string) reflect.Value {
	v := reflect.Indirect(reflect.ValueOf(info.Sys()))
	if v.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	return v.FieldByName(field)
}
func filesystemIdentity(info os.FileInfo) string {
	if dev := statField(info, "Dev"); dev.CanUint() {
		return fmt.Sprintf("dev:%d", dev.Uint())
	}
	return "unknown"
}

func inodeFor(path string, info os.FileInfo) inodeInfo {
	inode := inodeInfo{key: filepath.Clean(path), info: info, path: path}
	dev, ino := statField(info, "Dev"), statField(info, "Ino")
	if dev.CanUint() && ino.CanUint() && ino.Uint() != 0 {
		inode.key = fmt.Sprintf("dev:%d:ino:%d", dev.Uint(), ino.Uint())
		inode.stable = true
	}
	if blocks := statField(info, "Blocks"); blocks.CanInt() && blocks.Int() >= 0 {
		inode.allocated = uint64(blocks.Int()) * 512
		inode.known = true
	}
	return inode
}

func sameInodeKey(priorFiles map[string]inodeInfo, current os.FileInfo) string {
	for key, prior := range priorFiles {
		if prior.info != nil && os.SameFile(current, prior.info) {
			return key
		}
	}
	return ""
}

func identityLabel(identity string) string {
	if identity == "" {
		return "unknown"
	}
	return identity
}

func cacheRoots() []string {
	paths := []string{os.Getenv("HF_HOME"), os.Getenv("HF_HUB_CACHE"), os.Getenv("HUGGINGFACE_HUB_CACHE"), os.Getenv("TRANSFORMERS_CACHE")}
	if strings.TrimSpace(paths[0]) == "" {
		home, err := os.UserHomeDir()
		if err == nil {
			paths[0] = filepath.Join(home, ".cache", "huggingface")
		}
	}
	if strings.TrimSpace(paths[1]) == "" && strings.TrimSpace(paths[2]) == "" && strings.TrimSpace(paths[0]) != "" {
		paths[1] = filepath.Join(paths[0], "hub")
	}
	seen := map[string]bool{}
	var out []string
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		abs, err := filepath.Abs(path)
		if err != nil || seen[abs] {
			continue
		}
		seen[abs] = true
		out = append(out, abs)
	}
	return out
}
