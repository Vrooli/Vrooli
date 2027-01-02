package releasedesk

import (
	"fmt"
	"regexp"
	"strings"
)

// RenderBlocks turns evidence blocks into the Markdown body of a section.
func RenderBlocks(blocks []Block) string {
	var parts []string
	var bullets []string
	flush := func() {
		if len(bullets) > 0 {
			parts = append(parts, strings.Join(bullets, "\n"))
			bullets = nil
		}
	}
	for _, b := range blocks {
		if b.Kind == "bullet" {
			if b.Label != "" {
				bullets = append(bullets, "- **"+b.Label+":** "+b.Text)
			} else {
				bullets = append(bullets, "- "+b.Text)
			}
			continue
		}
		flush()
		parts = append(parts, b.Text)
	}
	flush()
	return strings.Join(parts, "\n\n")
}

var labelledBullet = regexp.MustCompile(`^[-*]\s+\*\*([^*]+?):?\*\*:?\s*(.*)$`)

// ParseBlocks reads operator Markdown back into blocks. Paragraphs and
// bullets whose text matches an earlier block keep that block's sources, so a
// small edit does not discard evidence for the untouched sentences. ok is
// false when the Markdown uses structure blocks cannot represent.
func ParseBlocks(prefix, markdown string, previous []Block) ([]Block, bool) {
	sourcesByText := map[string][]string{}
	for _, b := range previous {
		sourcesByText[normalizeBlockText(b.Label, b.Text)] = b.Sources
	}
	var blocks []Block
	ok := true
	add := func(kind, label, text string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		b := Block{ID: fmt.Sprintf("%s-e%d", prefix, len(blocks)+1), Kind: kind, Label: label, Text: text}
		b.Sources = sourcesByText[normalizeBlockText(label, text)]
		blocks = append(blocks, b)
	}
	for _, chunk := range strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n\n") {
		lines := strings.Split(strings.TrimSpace(chunk), "\n")
		if strings.TrimSpace(lines[0]) == "" {
			continue
		}
		first := strings.TrimSpace(lines[0])
		if hasAnyPrefix(first, "#", "```", "|", ">") {
			ok = false
			add("paragraph", "", strings.Join(lines, "\n"))
			continue
		}
		if hasAnyPrefix(first, "- ", "* ") {
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if !(hasAnyPrefix(line, "- ", "* ")) {
					ok = false
					continue
				}
				if m := labelledBullet.FindStringSubmatch(line); m != nil {
					add("bullet", strings.TrimSpace(m[1]), m[2])
				} else {
					add("bullet", "", strings.TrimSpace(line[2:]))
				}
			}
			continue
		}
		add("paragraph", "", strings.Join(lines, " "))
	}
	return blocks, ok
}

func normalizeBlockText(label, text string) string {
	return strings.ToLower(clean(label)) + "\x00" + strings.ToLower(clean(text))
}

// DraftMarkdown renders the whole draft: title, overview and sections.
func DraftMarkdown(d *Draft) string {
	var b strings.Builder
	if d.Title != "" {
		b.WriteString("# " + d.Title + "\n\n")
	}
	for _, s := range d.Sections {
		body := strings.TrimSpace(s.Markdown)
		if body == "" {
			continue
		}
		if s.Kind != "overview" {
			b.WriteString("## " + s.Heading + "\n\n")
		}
		b.WriteString(body + "\n\n")
	}
	return strings.TrimSpace(b.String()) + "\n"
}

// WordCount counts words in Markdown, ignoring markup characters.
func WordCount(markdown string) int {
	return len(strings.Fields(strings.NewReplacer("#", " ", "*", " ", "-", " ", "`", " ").Replace(markdown)))
}

func hasAnyPrefix(text string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}
