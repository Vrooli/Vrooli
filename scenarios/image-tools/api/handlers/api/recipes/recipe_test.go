package recipes

import (
	"testing"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"image-tools/internal/opid"
)

// buildSnapshot must accept each book-art preset's declared print_prep ink mode
// (colour or 1bit), not reject the colour presets that most books need.
func TestBuildSnapshotAcceptsBookArtPresetsColourAndInk(t *testing.T) {
	for _, preset := range []string{"book_art_cover", "book_art_illustration", "book_art_cover_art", "book_art_picture_book", "book_art_line_art"} {
		t.Run(preset, func(t *testing.T) {
			req := CreateRequest{
				OperationID: "00000000-0000-4000-8000-000000000001",
				PresetID:    preset,
				Params:      &sharedv1.AIParams{Prompt: "a quiet book illustration"},
				WidthIn:     6,
				HeightIn:    9,
			}
			receipt, input, err := buildSnapshot(req)
			if err != nil {
				t.Fatalf("buildSnapshot(%s): %v", preset, err)
			}
			if receipt.PresetID != preset || len(input.Steps) != 3 || input.Steps[0].Params["prompt"] == "" {
				t.Fatalf("unexpected snapshot/steps for %s: snapshot=%v steps=%d", preset, receipt.PresetID, len(input.Steps))
			}
			if input.Steps[2].Tool != opid.PrintPrep {
				t.Fatalf("%s final stage = %q, want print_prep", preset, input.Steps[2].Tool)
			}
		})
	}
}
