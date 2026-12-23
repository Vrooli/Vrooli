package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/api-core/storage"
)

// templateNames lists the bundled entry templates in a stable, human-readable order.
func templateNames() string {
	names := make([]string, 0, len(entryTemplates))
	for name := range entryTemplates {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

//go:embed templates/presentation.html
var presentationTemplate string

//go:embed templates/review-shell.html
var reviewShellTemplate string

//go:embed templates/before-after.html
var beforeAfterTemplate string

//go:embed templates/gallery.html
var galleryTemplate string

//go:embed templates/ux-decision.html
var uxDecisionTemplate string

//go:embed templates/option-compare.html
var optionCompareTemplate string

//go:embed templates/section-review.html
var sectionReviewTemplate string

// entryTemplates maps the --template values an agent can pass to `init` onto the bundled entry page.
// Each one covers a distinct way a design/redesign is presented; none imposes a format on the artifact.
var entryTemplates = map[string]string{
	"presentation":   presentationTemplate,
	"review-shell":   reviewShellTemplate,
	"before-after":   beforeAfterTemplate,
	"gallery":        galleryTemplate,
	"ux-decision":    uxDecisionTemplate,
	"option-compare": optionCompareTemplate,
	"section-review": sectionReviewTemplate,
}

// cmdInit scaffolds a managed work folder so an agent does not have to know where work lives or how it is
// shaped. It creates <works-home>/<slug>/ with a work.json and a presentation entry page, then prints the
// path. The agent drops its real files into that folder and runs `web-studio works sync`.
func cmdInit(args []string) error {
	fs := newFS("init")
	root := fs.String("root", "", "Works folder (default: <runtime-home>/data/vrooli/web-studio/works)")
	id := fs.String("id", "", "Work folder id (default: slug of the title)")
	project := fs.String("project", "", "Project id or name")
	target := fs.String("target", "", "Target scenario or app")
	scope := fs.String("scope", "page set", "Scope (full|page|page set|component|component set|one-off)")
	template := fs.String("template", "presentation", "Entry template ("+templateNames()+")")
	force := fs.Bool("force", false, "Write into a non-empty folder")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	title := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if title == "" {
		return errors.New("usage: web-studio init <title> [--project <name>] [--id <slug>]")
	}
	tmpl, ok := entryTemplates[*template]
	if !ok {
		return fmt.Errorf("unknown template %q (available: %s)", *template, templateNames())
	}
	home, err := worksHome(*root)
	if err != nil {
		return err
	}
	slug := strings.TrimSpace(*id)
	if slug == "" {
		slug = worksSlug(title)
	}
	if !folderID(slug) {
		return errors.New("could not derive a work id; pass --id")
	}
	dir := filepath.Join(home, slug)
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 && !*force {
		return fmt.Errorf("%s already has files; pass --force to add the scaffold anyway", dir)
	}
	if err := storage.EnsureDirectory(dir, 0o700); err != nil {
		return err
	}
	cfg := workConfig{
		Title: title, Project: strings.TrimSpace(*project), Target: strings.TrimSpace(*target),
		Artifact: "html", Scope: strings.TrimSpace(*scope), Entry: "index.html", Label: "presentation",
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	if err := storage.WriteFileAtomic(filepath.Join(dir, "work.json"), append(raw, '\n'), 0o600); err != nil {
		return err
	}
	page := strings.ReplaceAll(tmpl, "__WORK_TITLE__", html.EscapeString(title))
	if err := storage.WriteFileAtomic(filepath.Join(dir, "index.html"), []byte(page), 0o600); err != nil {
		return err
	}
	if *asJSON {
		printJSON(map[string]any{"work": slug, "path": dir, "title": title, "entry": "index.html", "label": cfg.Label, "template": *template})
		return nil
	}
	fmt.Printf("created work folder %s\n", dir)
	fmt.Printf("  work.json    title, project, entry (edit to add target/scope/notes)\n")
	fmt.Printf("  index.html   entry page (%s template; edit it, link your files)\n", *template)
	fmt.Printf("next: compose inputs for presentation, edit your files, then run `web-studio works sync %s`\n", slug)
	return nil
}

func cmdTemplates(args []string) error {
	fs := newFS("templates")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	options := map[string]string{
		"presentation":   "Present independent directions and link to their full prototypes.",
		"review-shell":   "Switch live app states and show contextual HTML notes alongside the preview.",
		"before-after":   "Compare two aligned views of the same page or component.",
		"gallery":        "Inspect a set of screenshots, variants or component states together.",
		"ux-decision":    "Today beside the proposal, one card per option, and how to answer.",
		"option-compare": "Compare two or three finished directions against the deciding criteria.",
		"section-review": "Approve, change or drop each section of a redesign with a note.",
	}
	if *asJSON {
		printJSON(options)
		return nil
	}
	for _, name := range strings.Split(templateNames(), ", ") {
		fmt.Printf("%-14s %s\n", name, options[name])
	}
	fmt.Println("Start with web-studio init <title> --template <name> --json")
	return nil
}
