package prose

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func sampleChart() *Chart {
	return &Chart{
		Title:  "Detector AI-likelihood",
		XLabel: "Deliverable",
		YLabel: "Score",
		Series: []ChartSeries{{
			Label: "ai-likelihood",
			Points: []ChartPoint{
				{Label: "itt-doors", Value: 0.004},
				{Label: "blog-3b1b", Value: 0.014},
			},
		}},
	}
}

func TestValidateAssetAcceptsChartAndImage(t *testing.T) {
	chart, err := ValidateAsset(Asset{Kind: AssetKindChart, Caption: "Scores", Chart: sampleChart()})
	require.NoError(t, err)
	require.Equal(t, "generated:chart", chart.Source)
	require.Nil(t, chart.Content)

	img, err := ValidateAsset(Asset{Kind: AssetKindImage, Content: []byte("png-bytes"), MediaType: "image/png"})
	require.NoError(t, err)
	require.Equal(t, "supplied:image", img.Source)
	require.NotEmpty(t, img.SHA256)
	require.NotEmpty(t, img.MediaType)
}

func TestValidateAssetRefusesBadInput(t *testing.T) {
	_, err := ValidateAsset(Asset{Kind: "video"})
	require.ErrorIs(t, err, ErrAssetKindUnsupported)

	_, err = ValidateAsset(Asset{Kind: AssetKindChart, Chart: &Chart{Series: []ChartSeries{{Label: "x"}}}})
	require.ErrorIs(t, err, ErrAssetChartEmpty)

	_, err = ValidateAsset(Asset{Kind: AssetKindImage})
	require.ErrorIs(t, err, ErrAssetImageEmpty)

	_, err = ValidateAsset(Asset{Kind: AssetKindImage, MediaType: "image/tiff", Content: []byte("x")})
	require.ErrorIs(t, err, ErrAssetMediaTypeUnsupported)

	_, err = ValidateAsset(Asset{Kind: AssetKindImage, MediaType: "image/png", Content: make([]byte, maxAssetBytes+1)})
	require.ErrorIs(t, err, ErrAssetImageTooLarge)
}

func TestUpsertAndRemoveAsset(t *testing.T) {
	assets := UpsertAsset(nil, Asset{ID: "a", Kind: AssetKindChart, Chart: sampleChart()})
	assets = UpsertAsset(assets, Asset{ID: "b", Kind: AssetKindChart, Chart: sampleChart()})
	assets[0] = Asset{ID: "a", Kind: AssetKindChart, Chart: sampleChart()}
	assets = UpsertAsset(assets, Asset{ID: "a", Kind: AssetKindChart, Caption: "corrected", Chart: sampleChart()})
	require.Len(t, assets, 2)
	require.Equal(t, "corrected", assets[0].Caption)

	var found bool
	assets, found = RemoveAsset(assets, "a")
	require.True(t, found)
	require.Len(t, assets, 1)

	_, found = RemoveAsset(assets, "missing")
	require.False(t, found)
}

func TestChartSVGIsDeterministicAndSelfContained(t *testing.T) {
	first := ChartSVG(*sampleChart())
	second := ChartSVG(*sampleChart())
	require.Equal(t, first, second, "the same spec must draw the same figure")
	require.Contains(t, first, "<svg")
	require.Contains(t, first, "Detector AI-likelihood")
	require.Contains(t, first, "itt-doors")
	require.NotContains(t, first, "<image", "a chart must not embed an external raster file")
	require.NotContains(t, first, "href=", "a chart must not reference an external file")
}

func TestAddAndRemoveDocumentAssetRoundTrips(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestService(t)
	doc := Document{ID: "doc-assets", Title: "Fixture", ProfileKey: "p", AssembledText: "One.\n\nTwo."}
	require.NoError(t, s.saveJSON(ctx, "prose_documents", doc.ID, doc))

	out, err := s.AddDocumentAsset(ctx, doc.ID, Asset{Kind: AssetKindChart, Caption: "Scores", Chart: sampleChart()})
	require.NoError(t, err)
	require.Len(t, out.Assets, 1)
	require.Equal(t, "scores", out.Assets[0].ID)

	// Adding another figure with no id derives a distinct one.
	out, err = s.AddDocumentAsset(ctx, doc.ID, Asset{Kind: AssetKindChart, Caption: "Scores", Chart: sampleChart()})
	require.NoError(t, err)
	require.Len(t, out.Assets, 2)
	require.Equal(t, "scores-2", out.Assets[1].ID)

	out, err = s.RemoveDocumentAsset(ctx, doc.ID, "scores")
	require.NoError(t, err)
	require.Len(t, out.Assets, 1)

	_, err = s.RemoveDocumentAsset(ctx, doc.ID, "scores")
	require.ErrorIs(t, err, ErrAssetNotFound)
}

func TestRenderDeliverableWritesDurableSelfContainedFiles(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestService(t)
	dir := t.TempDir()
	s.SetDeliverablesDir(filepath.Join(dir, "deliverables"))

	doc := Document{
		ID: "itt-doors", Title: "Every Door", ProfileKey: "p",
		AssembledText: "In this town, every door leads to the same hallway.\n\nExcept mine.",
		Assets: []Asset{{
			ID: "scores", Kind: AssetKindChart, Caption: "The detector's score",
			Source: "generated:chart", Chart: sampleChart(),
		}},
	}
	require.NoError(t, s.saveJSON(ctx, "prose_documents", doc.ID, doc))

	out, err := s.RenderDeliverable(ctx, doc.ID, RenderOptions{Byline: "Prose Studio"})
	require.NoError(t, err)
	require.Equal(t, "itt-doors", out.DeliverableID)
	require.Greater(t, out.Words, 0)
	require.Empty(t, out.PDF, "no browser in the test environment means no PDF, which is not an error")

	html := readFile(t, out.HTML)
	require.Contains(t, html, "<title>Every Door</title>")
	require.Contains(t, html, "In this town, every door leads to the same hallway.")
	require.Contains(t, html, "<svg", "the chart is inlined so the HTML is one portable file")
	require.NotContains(t, html, `src="http`, "self-contained: no external references")
	require.Contains(t, html, "The detector&#39;s score")

	md := readFile(t, out.Markdown)
	require.Contains(t, md, "# Every Door")
	require.Contains(t, md, "![The detector's score](assets/scores.svg)")

	require.FileExists(t, filepath.Join(filepath.Dir(out.HTML), "assets", "scores.svg"))
	require.FileExists(t, filepath.Join(filepath.Dir(out.HTML), "deliverable.json"))
}

func TestRenderDeliverableRequiresAssembledTextAndStorage(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestService(t)
	doc := Document{ID: "draft-only", Title: "Draft"}
	require.NoError(t, s.saveJSON(ctx, "prose_documents", doc.ID, doc))

	_, err := s.RenderDeliverable(ctx, doc.ID, RenderOptions{})
	require.ErrorIs(t, err, ErrDeliverablesUnavailable, "refuses without a declared storage root")

	s.SetDeliverablesDir(t.TempDir())
	_, err = s.RenderDeliverable(ctx, doc.ID, RenderOptions{})
	require.ErrorIs(t, err, ErrDocumentNotAssembled)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestParagraphsSplitOnBlankLines(t *testing.T) {
	require.Equal(t, []string{"One.", "Two.", "Three."}, paragraphs("One.\r\n\r\nTwo.\n\n\nThree."))
	require.True(t, strings.Contains(renderMarkdown("T", "", "Body.", nil), "# T"))
}
