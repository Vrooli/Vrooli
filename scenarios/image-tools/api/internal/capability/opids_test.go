package capability

import (
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Fields, selection labels, named ports, and route components can share the
// spelling of a tool. Recognise those uses by the expression containing the
// literal. Exempting whole files would leave a second catalog undetected.
func isField(id, before, after string) bool {
	end := func(expr string) bool { return strings.HasSuffix(strings.TrimSpace(before), expr) }
	start := func(expr string) bool { return strings.HasPrefix(strings.TrimSpace(after), expr) }
	switch id {
	case "overlay":
		return end("p.Name ==") || end("attachmentField =") || end("h.readOptionalImagePart(w, r,") ||
			end("mw.CreateFormFile(") || end("ctx.FlagDeclared(") || end("ctx.Flag(")
	case "caption":
		return start(": caption") || start(`, "visual-question-answering"`)
	case "filter":
		return start(`: "grayscale"`) || start(`: "blur"`) || start(", regexp.MustCompile(")
	case "parallax":
		return start(`: "*ParallaxSequence"`)
	case "metadata":
		return end(`"photos",`) || end("filepath.Join(out,") || start(": item.Metadata") || start(`: "object"`)
	case "adjust":
		return end("m.Act ==") || end(`"mend", "look",`)
	case "thumbnail":
		return end("parts[4] ==") || end("p[4] ==") || start(", photoThumbnailVersion,")
	case "canny", "segment":
		return end("Preprocessor =") || (id == "segment" && end("Name:") && strings.Contains(before, "Name:") && start(","))
	case "probe":
		return end(`"-p",`) && start(`, "--steps"`)
	}
	return false
}

func unboundIDs(name string, src []byte) []token.Position {
	var found []token.Position
	file := token.NewFileSet().AddFile(name, -1, len(src))
	var scan scanner.Scanner
	scan.Init(file, src, nil, 0)
	lines := strings.Split(string(src), "\n")
	for {
		pos, kind, lit := scan.Scan()
		if kind == token.EOF {
			return found
		}
		if kind != token.STRING {
			continue
		}
		id, err := strconv.Unquote(lit)
		if err != nil || (!Has(id) && !Default().Retired(id)) {
			continue
		}
		at := file.Position(pos)
		line := lines[at.Line-1]
		if !isField(id, line[:at.Column-1], line[at.Column-1+len(lit):]) {
			found = append(found, at)
		}
	}
}

func TestOperationIDsAreBound(t *testing.T) {
	for _, root := range []string{"../../../api", "../../../cli"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".generated.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, at := range unboundIDs(path, src) {
				t.Errorf("%s: use the generated opid constant for this operation", at)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnboundIDDetection(t *testing.T) {
	src := []byte("package example\n// operation == \"crop\"\nfunc bad(){ if operation == \"resize\" || other == `caption` || operation == \"\\x63rop\" { } }")
	if len(unboundIDs("outside.go", src)) != 3 {
		t.Fatal("undetected operation literals")
	}
}
