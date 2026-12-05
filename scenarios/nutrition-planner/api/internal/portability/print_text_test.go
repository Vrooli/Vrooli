package portability

import (
	"bytes"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

func TestJapanesePrintWrapPreservesEveryCharacter(t *testing.T) {
	pdf, err := newPDF("A4")
	if err != nil {
		t.Fatal(err)
	}
	text := "Café 温かいご飯を用意して、豆腐を加えます。１杯に½カップ"
	for _, style := range []string{"", "B"} {
		pdf.SetFont(printLatin, style, 10)
		lines := pdf.wrapText(text, 28)
		if len(lines) < 3 {
			t.Fatalf("expected a narrow wrap, got %v", lines)
		}
		var joined strings.Builder
		for _, line := range lines {
			if !line.japanese || line.text == "" || strings.HasPrefix(line.text, "、") || strings.HasPrefix(line.text, "。") {
				t.Fatalf("bad Japanese line: %+v", line)
			}
			joined.WriteString(line.text)
		}
		if omitWhitespace(joined.String()) != omitWhitespace(text) {
			t.Fatalf("wrapped text %q lost content from %q", joined.String(), text)
		}
		if pdf.family != printLatin || pdf.style != style {
			t.Fatalf("font selection leaked into the next line")
		}
	}
}

func TestJapaneseRecipeWeekAndShoppingPDFKeepSearchableText(t *testing.T) {
	name := "Café 胡麻豆腐 ½"
	label := "生姜と温かいご飯"
	long := strings.Repeat("豆腐を取り出して、生姜とご飯を別々に盛り付けます。", 190)
	const source = "原稿を残します。温度は95℃。"
	exports := map[string]struct {
		render func() ([]byte, error)
		want   []string
	}{
		"recipe": {
			render: func() ([]byte, error) {
				return RecipePDFWithOptions(recipe.Recipe{
					ID: "recipe", Revision: 7, Name: name, CanonicalYield: "2", OriginalText: source,
					Ingredients: []recipe.Ingredient{{ID: "rice", Name: label, Amount: "1", Unit: "カップ"}},
					Methods: []recipe.Method{{ID: "heat", Name: "下ごしらえ", Steps: []recipe.MethodStep{
						{ID: "mix", Title: "全体を混ぜる", Instruction: long, Inputs: []string{"rice"}, Outputs: []string{"準備したご飯"}},
					}}},
				}, RecipePDFOptions{PageSize: "LETTER", DisplayYield: "3"})
			},
			want: []string{name, label, "1.5 カップ", "準備したご飯", "下ごしらえ", long, source},
		},
		"week": {
			render: func() ([]byte, error) {
				return WeeklyPDF(planning.Draft{Occurrences: []planning.Occurrence{
					{Date: "2026-12-01", SlotName: "dinner", RecipeID: "recipe", RecipeName: name, Quantity: "1.5", Reason: "火曜日に持参する。"},
				}}, []shopping.Line{{Label: label, Aisle: "pantry", Need: "1.5 カップ"}})
			},
			want: []string{name, label, "1.5 カップ", "火曜日に持参する。"},
		},
		"groceries": {
			render: func() ([]byte, error) {
				return GroceryChecklistPDF([]GroceryChecklistLine{{Label: label, Need: "1½ カップ", Stock: "½ カップ"}}, "火曜日 · Café", "A4")
			},
			want: []string{label, "1½ カップ", "½ カップ", "火曜日 · Café"},
		},
	}
	extractor, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("Poppler PDF text extractor is unavailable")
	}
	for kind, export := range exports {
		t.Run(kind, func(t *testing.T) {
			data, err := export.render()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(bytes.ToLower(data), []byte("noochprintjp")) {
				t.Fatal("Japanese font was not embedded in the exported PDF")
			}
			cmd := exec.Command(extractor, "-raw", "-", "-")
			cmd.Stdin = bytes.NewReader(data)
			rendered, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			content := omitWhitespace(string(rendered))
			if kind == "recipe" {
				if !strings.Contains(content, "Page1of") || !strings.Contains(content, "Revision7") {
					t.Fatal("missing recipe continuation metadata")
				}
				content = strings.ReplaceAll(content, omitWhitespace(name+" · Revision 7"), "")
				content = regexp.MustCompile(`Page[0-9]+of[0-9]+`).ReplaceAllString(content, "")
			}
			for _, want := range export.want {
				if !strings.Contains(content, omitWhitespace(want)) {
					t.Errorf("export lost %q", string([]rune(want)[:min(len([]rune(want)), 80)]))
				}
			}
		})
	}
}

func TestLatinPrintUsesExistingFaces(t *testing.T) {
	pdf, err := RecipePDF(recipe.Recipe{Name: "Café crème", Notes: "Use ½ cup."})
	if err != nil {
		t.Fatal(err)
	}
	raw := bytes.ToLower(pdf)
	if bytes.Contains(raw, []byte("noochprintjp")) || !bytes.Contains(raw, []byte("dejavu")) {
		t.Fatal("Latin-only print changed fonts")
	}
}

func omitWhitespace(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value)
}
