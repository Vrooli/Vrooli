package formats

import (
	"fmt"
	"strings"
)

// A deliberately small source dialect shared by print and reflowable output.
// Unknown syntax stays visible. Never resolve embedded HTML or fetch media.
type block struct {
	kind   string
	text   string
	marker string
	level  int
}

func walkChapter(c chapter, visit func(block) error) error {
	if c.Title != "" {
		if err := visit(block{kind: "chapter", text: c.Title}); err != nil {
			return err
		}
	}
	remaining := strings.ReplaceAll(c.Text, "\r\n", "\n")
	fence := ""
	for remaining != "" {
		var line string
		line, remaining, _ = strings.Cut(remaining, "\n")
		if fence != "" && strings.TrimSpace(line) == fence {
			fence = ""
			continue
		}
		if fence == "" && startsFence(line) {
			fence = "```"
			continue
		}
		b := block{kind: "code", text: line}
		if fence == "" {
			b = proseLine(line)
		}
		if err := visit(b); err != nil {
			return err
		}
	}
	return nil
}

// Asterism scene breaks take precedence over the Markdown list prefix.
// Preserve the author's spacing in both editable and reflowable editions.
func isSceneBreak(line string) bool {
	return strings.Trim(line, " *\t") == "" && strings.Count(line, "*") >= 3
}

func proseLine(line string) block {
	n := len(line) - len(strings.TrimLeft(line, "#"))
	switch {
	case line == pageBreak:
		return block{kind: "break"}
	case n >= 1 && n <= 6 && strings.HasPrefix(line[n:], " "):
		return block{kind: "heading", text: line[n+1:], level: n}
	case isSceneBreak(line):
		return block{kind: "scene", text: line}
	case strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "), strings.HasPrefix(line, "• "):
		marker, text, _ := strings.Cut(line, " ")
		return block{kind: "bullet", text: text, marker: marker}
	case strings.HasPrefix(line, "> "):
		return block{kind: "quote", text: line[2:]}
	case tableCells(line) != nil:
		return block{kind: "row", text: line}
	default:
		return block{kind: "paragraph", text: line}
	}
}

func checkSize(size int) error {
	if size > maxUpload {
		return fmt.Errorf("formatted document exceeds 20 MiB")
	}
	return nil
}

func startsFence(line string) bool {
	suffix, ok := strings.CutPrefix(line, "```")
	return ok && !strings.Contains(suffix, "`")
}
