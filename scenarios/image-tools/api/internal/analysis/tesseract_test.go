package analysis

import (
	"context"
	"strings"
	"testing"
)

const sampleTSV = "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
	"1\t1\t0\t0\t0\t0\t0\t0\t640\t480\t-1\t\n" +
	"5\t1\t1\t1\t1\t1\t30\t10\t48\t11\t91\thello\n" +
	"5\t1\t1\t1\t1\t2\t90\t14\t46\t12\t84.5\tworld\n"

func TestTesseractWordBoxesForBookCovers(t *testing.T) {
	svc := mustService(t, Config{
		ModelInstalled: func(string) bool { return true },
		LookPath:       func(string) (string, error) { return "tesseract", nil },
		Run: func(_ context.Context, name string, args []string) ([]byte, error) {
			if !strings.Contains(strings.Join(args, " "), "tessedit_create_tsv=1") {
				t.Errorf("word coordinates missing from OCR options %q", args)
			}
			return []byte(sampleTSV + "5\t1\t1\t1\t2\t1\t36\t40\t28\t12\t56.0\tagain\n"), nil
		},
	})
	res, err := svc.OCR(t.Context(), []byte("cover"))
	if err != nil || len(res.Blocks) != 3 || res.FullText != "hello world\nagain" {
		t.Fatalf("read cover: %+v %v", res, err)
	}
	if word := res.Blocks[1]; word.Text != "world" || word.Confidence != 0.845 || word.Box != (Box{X: 90, Y: 14, Width: 46, Height: 12}) {
		t.Fatalf("word confidence and bounding rectangle: %+v", word)
	}
}

func TestTesseractResultRejectsInvalidRowsAndAllowsBlankPage(t *testing.T) {
	for _, raw := range []string{"unstructured", sampleTSV + "5", strings.Replace(sampleTSV, "90", "-4", 1), strings.Replace(sampleTSV, "84.5", "NaN", 1)} {
		if _, err := tesseractResult([]byte(raw)); err == nil {
			t.Error("malformed result accepted")
		}
	}
	first, _, _ := strings.Cut(sampleTSV, "\n5")
	if got, err := tesseractResult([]byte(first)); err != nil || got.FullText != "" || len(got.Blocks) != 0 {
		t.Fatalf("blank page: %+v %v", got, err)
	}
}
