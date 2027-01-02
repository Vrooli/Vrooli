package channelmanager

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// PreviewInput is metadata only. Media bytes stay with the asset owner; the
// release gate needs only dimensions and disclosure placement evidence.
type PreviewInput struct {
	PlatformID                string
	Caption                   string
	Title                     string
	PostType                  string
	FormatKind                string
	MediaWidth                int
	MediaHeight               int
	DisclosureVisible         bool
	DisclosureInVisibleRegion bool
	FirstComment              string
}

type PostPreview struct {
	Caption            string
	Title              string
	TitleTruncated     bool
	CaptionTruncated   bool
	MediaPresentation  string
	DisclosureRequired bool
	ReleaseAllowed     bool
	BlockingErrors     []string
	FirstComment       string
}

// PreviewRelease is descriptor-driven: it contains no per-platform branch.
// A platform can opt into a caption limit or preferred media dimensions by
// extending its descriptor; absent limits preserve the complete caption.
func (s *Service) PreviewRelease(input PreviewInput) (PostPreview, error) {
	platform, ok := s.Platforms[input.PlatformID]
	if !ok {
		return PostPreview{}, fmt.Errorf("unknown platform %q", input.PlatformID)
	}
	caption, truncated := truncateCaption(input.Caption, platform.CaptionLimit)
	title, titleTruncated := truncateCaption(input.Title, platform.TitleLimit)
	preview := PostPreview{Caption: caption, Title: title, CaptionTruncated: truncated, TitleTruncated: titleTruncated, DisclosureRequired: platform.DisclosureRequired, ReleaseAllowed: true, FirstComment: input.FirstComment, MediaPresentation: "native"}
	preview.checkFormat(platform, input)
	if platform.DisclosureRequired && !(input.DisclosureVisible && input.DisclosureInVisibleRegion) {
		preview.BlockingErrors = append(preview.BlockingErrors, "required disclosure is not visible in the rendered post")
	}
	if input.FirstComment != "" && !platform.FirstCommentSupported {
		preview.BlockingErrors = append(preview.BlockingErrors, "first comments are not supported by this platform descriptor")
	}
	preview.ReleaseAllowed = len(preview.BlockingErrors) == 0
	return preview, nil
}

func parseAspectRatio(value string) (float64, bool) {
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return 0, false
	}
	width, widthErr := strconv.ParseFloat(parts[0], 64)
	height, heightErr := strconv.ParseFloat(parts[1], 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return 0, false
	}
	return width / height, true
}

func truncateCaption(caption string, limit int) (string, bool) {
	if limit < 1 || len([]rune(caption)) <= limit {
		return caption, false
	}
	runes := []rune(strings.TrimSpace(caption))
	if len(runes) <= limit {
		return string(runes), false
	}
	return string(runes[:limit]), true
}

func (p *PostPreview) checkFormat(d Platform, input PreviewInput) {
	if input.PostType != "" {
		i := slices.IndexFunc(d.PostTypes, func(t PostType) bool { return t.ID == input.PostType && t.FormatKind == input.FormatKind })
		if i < 0 {
			p.BlockingErrors = append(p.BlockingErrors, "post type is not supported by this platform format")
		} else if d.PostTypes[i].TitleRequired && strings.TrimSpace(input.Title) == "" {
			p.BlockingErrors = append(p.BlockingErrors, "a title is required")
		}
	}
	if input.FormatKind == "" {
		p.BlockingErrors = append(p.BlockingErrors, "media format is required")
	}
	for _, format := range d.Formats {
		if format.Kind == input.FormatKind {
			p.checkDimensions(format, input.MediaWidth, input.MediaHeight)
			return
		}
	}
	p.BlockingErrors = append(p.BlockingErrors, "media format is not supported by this platform")
}

func (p *PostPreview) checkDimensions(f Format, width, height int) {
	if !f.acceptsDimensions(width, height) {
		p.BlockingErrors = append(p.BlockingErrors, "media dimensions are outside platform descriptor limits")
		return
	}
	target, ok := parseAspectRatio(f.PreferredAspectRatio)
	if ok && width > 0 && height > 0 && f.PreviewFit != "" && float64(width)/float64(height) != target {
		p.MediaPresentation = f.PreviewFit
	}
}

func (f Format) acceptsDimensions(w, h int) bool {
	return f.TextOnly || w >= f.MinWidth && h >= f.MinHeight && w <= f.MaxWidth && h <= f.MaxHeight
}
