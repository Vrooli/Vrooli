package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
)

var errPackage = errors.New("unexpected website client package, installer or binary identity")

// Check the actual scenario-to-plugin output. The external release signer
// and reviewer must still approve the exact digest and all scripts.
func (platform target) inspectClient(archive []byte) (map[string][]byte, string, error) {
	executable := platform.executable()
	expected := map[string]int64{
		"mcp.json": dataMode, "plugin.json": dataMode, "skills/verify-website/SKILL.md": dataMode,
		"verification/INSTALL.md": dataMode, "verification/SHA256SUMS": dataMode,
		"verification/install.sh": execMode, executable: execMode,
	}
	buf := bytes.NewReader(archive)
	z, err := gzip.NewReader(buf)
	if err != nil {
		return nil, "", errPackage
	}
	defer z.Close()
	z.Multistream(false)
	t := tar.NewReader(io.LimitReader(z, maxExpanded))
	files := map[string][]byte{}
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil || h.Typeflag != tar.TypeReg || h.Linkname != "" || len(h.PAXRecords) != 0 || expected[h.Name] == 0 || h.Mode != expected[h.Name] || h.Size <= 0 || h.Size > maxArchive || (h.Name != executable && h.Size > 128<<10) {
			return nil, "", errPackage
		}
		b, err := io.ReadAll(t)
		if err != nil || int64(len(b)) != h.Size {
			return nil, "", errPackage
		}
		files[h.Name] = b
		delete(expected, h.Name)
	}
	if n, err := io.CopyN(io.Discard, z, 1); n != 0 || err != io.EOF || buf.Len() != 0 || len(expected) != 0 {
		return nil, "", errPackage
	}
	var p struct {
		Schema      string `json:"$schema"`
		Description string `json:"description"`
		Name        string `json:"name"`
		Version     string `json:"version"`
	}
	var config struct {
		Schema     string `json:"$schema"`
		MCPServers map[string]struct {
			Args    []string `json:"args"`
			Command string   `json:"command"`
			Type    string   `json:"type"`
		} `json:"mcpServers"`
	}
	const schema = "https://agent-plugins.org/schemas/1.0.0/"
	if !metadata(files["plugin.json"], &p) || p.Name != "website-verification" || p.Description == "" ||
		p.Schema != schema+"plugin.schema.json" || !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(p.Version) ||
		!metadata(files["mcp.json"], &config) || config.Schema != schema+"mcp.schema.json" {
		return nil, "", errPackage
	}
	entry := config.MCPServers[p.Name]
	if len(config.MCPServers) != 1 || entry.Command != "./"+executable || entry.Type != "stdio" || !slices.Equal(entry.Args, []string{"--service"}) {
		return nil, "", errPackage
	}
	hash := digest(files[executable])
	if string(files["verification/SHA256SUMS"]) != hash+"  bin/"+path.Base(executable)+"\n" {
		return nil, "", errPackage
	}
	build, err := platform.validateBinary(files[executable])
	if err != nil {
		return nil, "", err
	}
	return files, fmt.Sprintf("scenario-to-plugin/%s@%s %s %s sha256:%s", p.Name, p.Version, build.Path, build.GoVersion, hash), nil
}

// The owner emits canonical indented JSON. Reject duplicate fields and
// additional host actions or environment alongside the declared command.
func metadata(data []byte, v any) bool {
	if json.Unmarshal(data, v) != nil {
		return false
	}
	canonical, err := json.MarshalIndent(v, "", "  ")
	return err == nil && bytes.Equal(canonical, data)
}
