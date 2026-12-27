package server

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

//go:embed targets.json
var libraryTargets []byte

type libraryResponse struct {
	Targets []json.RawMessage `json:"targets"`
	Formats map[string]string `json:"formats"`
	Skills  map[string]string `json:"skills"`
}

func libraryResources(w http.ResponseWriter, _ *http.Request) {
	data := libraryResponse{Formats: map[string]string{}, Skills: map[string]string{}}
	if err := json.Unmarshal(libraryTargets, &data.Targets); err != nil {
		writeError(w, 500, "invalid_targets", "Cannot load video references")
		return
	}
	// Read the published Markdown on demand so skill revisions appear without a rebuild.
	// Keep references available in installations missing some authored material.
	if root, err := repocontract.FindRepoRootFromEnvOrCWD(); err == nil {
		core := filepath.Join(root, "scenarios/prompt-manager/store/skills/packs/core")
		studio := filepath.Join(root, "scenarios/video-studio/skills")
		read := func(dir, name, key string, dest map[string]string) {
			if body, err := os.ReadFile(filepath.Join(dir, name, "SKILL.md")); err == nil {
				dest[key] = string(body)
			}
		}
		entries, _ := os.ReadDir(core)
		for _, entry := range entries {
			if slug, ok := strings.CutPrefix(entry.Name(), "video-format-"); ok && entry.IsDir() {
				read(core, entry.Name(), slug, data.Formats)
			}
		}
		for _, name := range strings.Fields("video-research video-edit video-prose video-music video-broll video-voice video-delivery video-capture video-styles video-approaches video-review") {
			read(core, name, name, data.Skills)
		}
		for _, name := range []string{"video-studio-minecraft", "video-studio-roblox"} {
			read(studio, name, name, data.Skills)
		}
	}
	writeJSON(w, http.StatusOK, data)
}
