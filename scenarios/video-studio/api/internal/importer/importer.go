// Package importer migrates an existing video library catalog into Video Studio.
package importer

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"video-studio/internal/library"
	"video-studio/internal/store"
)

type Catalog struct {
	Schema          string           `json:"schema"`
	GeneratedAt     string           `json:"generated_at"`
	Videos          []CatalogVideo   `json:"videos"`
	PartialMaterial []CatalogPartial `json:"partial_material"`
}

type CatalogVideo struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Lane            string   `json:"lane"`
	Status          string   `json:"status"`
	Origin          string   `json:"origin"`
	DeliverableID   string   `json:"deliverable_id"`
	Version         string   `json:"version"`
	Role            string   `json:"role"`
	Kind            string   `json:"kind"`
	Owner           string   `json:"owner"`
	Summary         string   `json:"summary"`
	Score           *float64 `json:"score"`
	Feedback        []any    `json:"feedback"`
	ReviewDate      *string  `json:"review_date"`
	OriginalPath    string   `json:"original_path"`
	ProjectPath     string   `json:"project_path"`
	ProjectURL      string   `json:"project_url"`
	ManifestPath    string   `json:"manifest_path"`
	Adopted         bool     `json:"adopted"`
	DurationSeconds float64  `json:"duration_seconds"`
	Width           int      `json:"width"`
	Height          int      `json:"height"`
	FPS             float64  `json:"fps"`
	VideoCodec      string   `json:"video_codec"`
	AudioCodec      string   `json:"audio_codec"`
	HasAudio        bool     `json:"has_audio"`
	SizeBytes       int64    `json:"size_bytes"`
	Sha256          string   `json:"sha256"`
	Mtime           string   `json:"mtime"`
	Aliases         []string `json:"aliases"`
	Thumbnail       string   `json:"thumbnail"`
}

type CatalogPartial struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Lane            string   `json:"lane"`
	Status          string   `json:"status"`
	Origin          string   `json:"origin"`
	Kind            string   `json:"kind"`
	Owner           string   `json:"owner"`
	Summary         string   `json:"summary"`
	OriginalPath    string   `json:"original_path"`
	ProjectPath     string   `json:"project_path"`
	Score           *float64 `json:"score"`
	Feedback        []any    `json:"feedback"`
	ReviewDate      *string  `json:"review_date"`
	DurationSeconds float64  `json:"duration_seconds"`
	Width           int      `json:"width"`
	Height          int      `json:"height"`
	FPS             float64  `json:"fps"`
	VideoCodec      string   `json:"video_codec"`
	AudioCodec      string   `json:"audio_codec"`
	HasAudio        bool     `json:"has_audio"`
	SizeBytes       int64    `json:"size_bytes"`
	Mtime           string   `json:"mtime"`
}

type Options struct {
	CatalogPath string
	SourceRoot  string
	Mode        string // "managed" (default) or "reference"
}

type Summary struct {
	CatalogPath     string `json:"catalog_path"`
	SourceRoot      string `json:"source_root"`
	Mode            string `json:"mode"`
	Works           int    `json:"works"`
	Versions        int    `json:"versions"`
	Media           int    `json:"media"`
	Locations       int    `json:"locations"`
	Reviews         int    `json:"reviews"`
	CopiedFiles     int    `json:"copied_files"`
	CopiedBytes     int64  `json:"copied_bytes"`
	PartialWorks    int    `json:"partial_works"`
	PartialVersions int    `json:"partial_versions"`
	Verified        int    `json:"verified"`
	Unresolved      int    `json:"unresolved"`
}

type Importer struct {
	store    *store.Store
	resolver *library.Resolver
}

func New(s *store.Store, r *library.Resolver) *Importer {
	return &Importer{store: s, resolver: r}
}

func LoadCatalog(path string) (Catalog, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Catalog{}, err
	}
	var c Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return Catalog{}, fmt.Errorf("parse catalog: %w", err)
	}
	return c, nil
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := true
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "untitled"
	}
	return out
}

func shortHash(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])[:12]
}

func (im *Importer) Run(ctx context.Context, opts Options) (Summary, error) {
	if opts.CatalogPath == "" {
		return Summary{}, fmt.Errorf("catalog_path is required")
	}
	if opts.Mode == "" {
		opts.Mode = "managed"
	}
	if opts.Mode != "managed" && opts.Mode != "reference" {
		return Summary{}, fmt.Errorf("mode must be managed or reference")
	}
	catalog, err := LoadCatalog(opts.CatalogPath)
	if err != nil {
		return Summary{}, err
	}
	if opts.SourceRoot == "" {
		opts.SourceRoot = filepath.Dir(opts.CatalogPath)
	}
	summary := Summary{CatalogPath: opts.CatalogPath, SourceRoot: opts.SourceRoot, Mode: opts.Mode}
	idCounts := map[string]int{}
	for i := range catalog.Videos {
		idCounts[catalog.Videos[i].ID]++
	}
	for i := range catalog.Videos {
		if err := im.importVideo(ctx, &catalog.Videos[i], idCounts, opts, &summary); err != nil {
			return summary, fmt.Errorf("import video %s: %w", catalog.Videos[i].ID, err)
		}
	}
	// Stable order for partials so repeats produce identical output.
	partials := append([]CatalogPartial(nil), catalog.PartialMaterial...)
	sort.SliceStable(partials, func(i, j int) bool { return partials[i].OriginalPath < partials[j].OriginalPath })
	for i := range partials {
		if err := im.importPartial(ctx, &partials[i], opts, &summary); err != nil {
			return summary, fmt.Errorf("import partial %s: %w", partials[i].OriginalPath, err)
		}
	}
	if err := im.store.RecordImportRun(ctx, opts.CatalogPath, opts.Mode, summary); err != nil {
		return summary, err
	}
	return summary, nil
}

func (im *Importer) resolveSource(projectPath, originalPath, sourceRoot string) string {
	cands := []string{}
	if projectPath != "" {
		if filepath.IsAbs(projectPath) {
			cands = append(cands, projectPath)
		} else {
			if sourceRoot != "" {
				cands = append(cands, filepath.Join(sourceRoot, strings.TrimPrefix(filepath.ToSlash(projectPath), "docs/videos/")))
				cands = append(cands, filepath.Join(sourceRoot, projectPath))
			}
			cands = append(cands, projectPath)
		}
	}
	if originalPath != "" {
		cands = append(cands, originalPath)
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func fileURI(path string) string {
	return "file://" + filepath.ToSlash(path)
}

func existsPtr(path string) *bool {
	b := false
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		b = true
	}
	return &b
}

func feedbackString(feedback []any) string {
	if len(feedback) == 0 {
		return ""
	}
	if len(feedback) == 1 {
		if s, ok := feedback[0].(string); ok {
			return s
		}
	}
	raw, err := json.Marshal(feedback)
	if err != nil {
		return fmt.Sprint(feedback)
	}
	return string(raw)
}

func (im *Importer) importVideo(ctx context.Context, v *CatalogVideo, idCounts map[string]int, opts Options, sum *Summary) error {
	workID := slug(v.DeliverableID)
	if v.DeliverableID == "" {
		workID = slug(v.Title)
	}
	if workID == "untitled" && v.ID != "" {
		workID = slug(v.ID)
	}
	versionID := v.ID
	if versionID == "" {
		if v.Sha256 != "" {
			versionID = workID + "-" + v.Sha256[:12]
		} else {
			versionID = workID + "-" + shortHash(v.OriginalPath+v.Title)
		}
	} else if idCounts[v.ID] > 1 {
		// Catalog ids collided for format/recut siblings; disambiguate every
		// member deterministically so no exact version is overwritten.
		suffix := shortHash(v.Sha256 + "|" + v.ProjectPath + "|" + v.OriginalPath)
		versionID = versionID + "-" + suffix[:8]
	}
	summary := v.Summary
	if summary == "" {
		summary = v.Title
	}
	if err := im.store.UpsertWork(ctx, store.Work{
		ID: workID, Title: v.Title, Summary: summary, Category: v.Category, Lane: v.Lane,
		Status: v.Status, Scope: "project",
	}); err != nil {
		return err
	}
	sum.Works++
	version := store.Version{
		ID: versionID, WorkID: workID, VersionLabel: v.Version, Role: v.Role, Kind: v.Kind,
		Status: v.Status, Origin: v.Origin, Owner: v.Owner, DeliverableID: v.DeliverableID,
		ManifestPath: v.ManifestPath, Summary: v.Summary, DurationSeconds: v.DurationSeconds,
		Width: v.Width, Height: v.Height, FPS: v.FPS, VideoCodec: v.VideoCodec, AudioCodec: v.AudioCodec,
		HasAudio: v.HasAudio, SizeBytes: v.SizeBytes, Sha256: v.Sha256, Mtime: v.Mtime, Aliases: v.Aliases,
	}
	if err := im.store.UpsertVersion(ctx, version); err != nil {
		return err
	}
	sum.Versions++

	pictureMediaID := "media-" + versionID
	media := store.Media{
		ID: pictureMediaID, VersionID: versionID, Role: "picture",
		Container:       strings.TrimPrefix(strings.ToLower(filepath.Ext(v.ProjectPath)), "."),
		DurationSeconds: v.DurationSeconds, Width: v.Width, Height: v.Height, FPS: v.FPS,
		VideoCodec: v.VideoCodec, AudioCodec: v.AudioCodec, HasAudio: v.HasAudio,
		SizeBytes: v.SizeBytes, Sha256: v.Sha256, MetadataJSON: "{}",
	}
	if media.Container == "" {
		media.Container = strings.TrimPrefix(strings.ToLower(filepath.Ext(v.OriginalPath)), ".")
	}
	if media.Container == "" {
		media.Container = "mp4"
	}
	media.MimeType = library.MimeForExt("x." + media.Container)
	if err := im.store.UpsertMedia(ctx, media); err != nil {
		return err
	}
	sum.Media++

	srcPath := im.resolveSource(v.ProjectPath, v.OriginalPath, opts.SourceRoot)
	if opts.Mode == "managed" && srcPath != "" {
		stored, err := im.resolver.StoreCopy(srcPath, "media")
		if err != nil {
			return fmt.Errorf("copy managed media: %w", err)
		}
		available := true
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := im.store.UpsertLocation(ctx, store.UpsertLocationParams{
			MediaID: pictureMediaID, URI: stored.URI, Scheme: "storage",
			Provider: "video-studio", StorageScenario: library.SelfScenario, StorageClass: "data",
			StorageSubpath: stored.RelSubpath, Label: "managed-master", Managed: true,
			Available: &available, VerifiedChecksum: stored.Sha256, VerifiedSizeBytes: stored.SizeBytes,
			VerifiedAt: now, Rights: "own-work", Retention: "durable", PromotionStatus: "managed",
		}); err != nil {
			return err
		}
		sum.Locations++
		sum.CopiedFiles++
		sum.CopiedBytes += stored.SizeBytes
		sum.Verified++
	} else if srcPath != "" {
		uri := fileURI(srcPath)
		if _, err := im.store.UpsertLocation(ctx, store.UpsertLocationParams{
			MediaID: pictureMediaID, URI: uri, Scheme: "file", Provider: "registered-external",
			Label: "external-file", Managed: false, Available: existsPtr(srcPath),
			Rights: "own-work", Retention: "reclaimable", PromotionStatus: "external",
		}); err != nil {
			return err
		}
		sum.Locations++
	} else {
		sum.Unresolved++
	}

	// Keep the original deliverable/research location as provenance, even after
	// a managed copy exists. It is reclaimable, never the primary playable copy.
	if v.OriginalPath != "" && srcPath != filepath.Clean(v.OriginalPath) {
		uri := fileURI(v.OriginalPath)
		if _, err := im.store.UpsertLocation(ctx, store.UpsertLocationParams{
			MediaID: pictureMediaID, URI: uri, Scheme: "file", Provider: "original",
			Label: "original", Managed: false, Available: existsPtr(v.OriginalPath),
			Rights: "own-work", Retention: "reclaimable", PromotionStatus: "external",
		}); err != nil {
			return err
		}
		sum.Locations++
	}

	// Thumbnail media record, when a thumbnail file was supplied.
	if v.Thumbnail != "" {
		thumbPath := im.resolveSource(v.Thumbnail, "", opts.SourceRoot)
		if thumbPath != "" {
			thumbMediaID := "media-" + versionID + "-thumb"
			sha, size, err := library.HashFile(thumbPath)
			if err != nil {
				return err
			}
			st := store.Media{
				ID: thumbMediaID, VersionID: versionID, Role: "thumbnail",
				MimeType: library.MimeForExt(thumbPath), Container: strings.TrimPrefix(strings.ToLower(filepath.Ext(thumbPath)), "."),
				SizeBytes: size, Sha256: sha, MetadataJSON: "{}",
			}
			if err := im.store.UpsertMedia(ctx, st); err != nil {
				return err
			}
			sum.Media++
			if opts.Mode == "managed" {
				stored, err := im.resolver.StoreCopy(thumbPath, "media/thumbnails")
				if err != nil {
					return err
				}
				available := true
				now := time.Now().UTC().Format(time.RFC3339)
				if _, err := im.store.UpsertLocation(ctx, store.UpsertLocationParams{
					MediaID: thumbMediaID, URI: stored.URI, Scheme: "storage", Provider: "video-studio",
					StorageScenario: library.SelfScenario, StorageClass: "data",
					StorageSubpath: stored.RelSubpath, Label: "managed-thumbnail", Managed: true,
					Available: &available, VerifiedChecksum: stored.Sha256, VerifiedSizeBytes: stored.SizeBytes,
					VerifiedAt: now, Rights: "own-work", Retention: "durable", PromotionStatus: "managed",
				}); err != nil {
					return err
				}
				sum.Locations++
				sum.CopiedFiles++
				sum.CopiedBytes += stored.SizeBytes
			}
		}
	}

	if v.Score != nil || len(v.Feedback) > 0 {
		reviewedAt := ""
		if v.ReviewDate != nil {
			reviewedAt = *v.ReviewDate
		}
		if _, err := im.store.AddReview(ctx, store.Review{
			ID: "catalog-" + versionID, VersionID: versionID, Reviewer: "catalog-import",
			Rating: v.Score, Decision: "", Feedback: feedbackString(v.Feedback),
			Source: "catalog", ReviewedAt: reviewedAt,
		}); err != nil {
			return err
		}
		sum.Reviews++
	}
	return nil
}

func partialRunKey(owner, originalPath string) string {
	ownerKey := owner
	if ownerKey == "" {
		ownerKey = filepath.Dir(originalPath)
	}
	normalized := filepath.ToSlash(ownerKey)
	if idx := strings.Index(normalized, "/runs/"); idx >= 0 {
		rest := normalized[idx+len("/runs/"):]
		if seg := strings.SplitN(rest, "/", 2)[0]; seg != "" {
			return seg
		}
	}
	return ownerKey
}

func (im *Importer) importPartial(ctx context.Context, p *CatalogPartial, _ Options, sum *Summary) error {
	ownerKey := partialRunKey(p.Owner, p.OriginalPath)
	workID := "research-" + shortHash(ownerKey)
	title := filepath.Base(strings.TrimSuffix(ownerKey, "/"))
	if title == "" || title == "." || title == "/" {
		title = "Research partials"
	}
	if err := im.store.UpsertWorkWithDefault(ctx, store.Work{
		ID: workID, Title: title, Summary: p.Summary, Category: "research",
		Lane: p.Lane, Status: "research", Scope: "research",
	}, "supporting"); err != nil {
		return err
	}
	sum.PartialWorks++
	versionID := "partial-" + shortHash(p.OriginalPath+p.Title)
	status := p.Status
	if status == "" {
		status = "research-partial"
	}
	if err := im.store.UpsertVersion(ctx, store.Version{
		ID: versionID, WorkID: workID, VersionLabel: p.Title, Role: "partial", Kind: p.Kind,
		Status: status, Origin: p.Origin, Owner: p.Owner, Summary: p.Summary,
		DurationSeconds: p.DurationSeconds, Width: p.Width, Height: p.Height, FPS: p.FPS,
		VideoCodec: p.VideoCodec, AudioCodec: p.AudioCodec, HasAudio: p.HasAudio,
		SizeBytes: p.SizeBytes, Mtime: p.Mtime,
	}); err != nil {
		return err
	}
	sum.PartialVersions++
	sum.Versions++
	mediaID := "media-" + versionID
	container := strings.TrimPrefix(strings.ToLower(filepath.Ext(p.OriginalPath)), ".")
	if container == "" {
		container = "mp4"
	}
	if err := im.store.UpsertMedia(ctx, store.Media{
		ID: mediaID, VersionID: versionID, Role: "picture", Container: container,
		MimeType: library.MimeForExt(p.OriginalPath), DurationSeconds: p.DurationSeconds,
		Width: p.Width, Height: p.Height, FPS: p.FPS, VideoCodec: p.VideoCodec,
		AudioCodec: p.AudioCodec, HasAudio: p.HasAudio, SizeBytes: p.SizeBytes,
		MetadataJSON: "{}",
	}); err != nil {
		return err
	}
	sum.Media++
	if p.OriginalPath != "" {
		uri := fileURI(p.OriginalPath)
		if _, err := im.store.UpsertLocation(ctx, store.UpsertLocationParams{
			MediaID: mediaID, URI: uri, Scheme: "file", Provider: "research",
			Label: "research-partial", Managed: false, Available: existsPtr(p.OriginalPath),
			Rights: "research-internal", Retention: "research-ephemeral", PromotionStatus: "external",
		}); err != nil {
			return err
		}
		sum.Locations++
	} else {
		sum.Unresolved++
	}
	if p.Score != nil || len(p.Feedback) > 0 {
		reviewedAt := ""
		if p.ReviewDate != nil {
			reviewedAt = *p.ReviewDate
		}
		if _, err := im.store.AddReview(ctx, store.Review{
			ID: "catalog-" + versionID, VersionID: versionID, Reviewer: "catalog-import",
			Rating: p.Score, Feedback: feedbackString(p.Feedback), Source: "catalog", ReviewedAt: reviewedAt,
		}); err != nil {
			return err
		}
		sum.Reviews++
	}
	return nil
}
