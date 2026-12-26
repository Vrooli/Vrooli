package recipes

import (
	"testing"

	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	"google.golang.org/protobuf/proto"
)

// buildSnapshot must accept each book-art preset's declared print_prep ink mode
// (colour or 1bit), not reject the colour presets that most books need.
func TestBuildSnapshotAcceptsBookArtPresetsColourAndInk(t *testing.T) {
	expand := func(op string, params *aiv1.AIParams, _, _ string) (string, *aiv1.AIParams) {
		return "text_to_image", proto.Clone(params).(*aiv1.AIParams)
	}
	for _, preset := range []string{"book_art_cover", "book_art_illustration", "book_art_cover_art", "book_art_picture_book", "book_art_line_art"} {
		t.Run(preset, func(t *testing.T) {
			req := CreateRequest{
				OperationID: "00000000-0000-4000-8000-000000000001",
				PresetID:    preset,
				Params:      &aiv1.AIParams{Prompt: "a quiet book illustration"},
				WidthIn:     6,
				HeightIn:    9,
			}
			snapshot, steps, params, err := buildSnapshot(req, expand)
			if err != nil {
				t.Fatalf("buildSnapshot(%s): %v", preset, err)
			}
			if snapshot["preset_id"] != preset || len(steps) != 3 || params.GetPrompt() == "" {
				t.Fatalf("unexpected snapshot/steps for %s: snapshot=%v steps=%d", preset, snapshot["preset_id"], len(steps))
			}
			if steps[2].Operation != "print_prep" {
				t.Fatalf("%s final stage = %q, want print_prep", preset, steps[2].Operation)
			}
		})
	}
}
