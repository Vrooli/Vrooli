// This file materializes admitted MCP selections inside a run private runtime home.
package orchestration

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"agent-manager/internal/domain"
	"agent-manager/internal/runstate"

	"github.com/google/uuid"
	"github.com/pelletier/go-toml/v2"
	"github.com/vrooli/cli-core/mcpcatalog"
)

const claudeMCPConfigEnv = "VROOLI_AGENT_MCP_CONFIG"

// PrepareRunMCPConfig materializes an admitted selection inside its private
// runtime home. It rejects catalog drift on resume instead of silently changing
// a retained run's tools.
func PrepareRunMCPConfig(root string, runID uuid.UUID, cfg *domain.RunConfig, sessionEnv map[string]string) error {
	if cfg == nil {
		return nil
	}
	selectionMode := mcpcatalog.RunSelectionMode(string(cfg.RunnerType))
	if selectionMode == "unsupported" && len(cfg.MCPServers) == 0 {
		return nil
	}
	if len(cfg.MCPServers) > 0 && cfg.NetworkAccess.Effective() == domain.NetworkAccessNone {
		return fmt.Errorf("MCP selection cannot be materialized for network-denied execution")
	}
	if selectionMode != "strict" && selectionMode != "managed" {
		return fmt.Errorf("no run-scoped MCP adapter for runner %q", cfg.RunnerType)
	}
	catalog := mcpcatalog.Catalog{SchemaVersion: mcpcatalog.SchemaVersion}
	if len(cfg.MCPServers) > 0 {
		path, err := mcpcatalog.DefaultConfigPath()
		if err != nil {
			return err
		}
		catalog, err = mcpcatalog.Load(path)
		if err != nil {
			return err
		}
	}
	// Even an empty selection gets a renderer-produced config, so project or
	// user MCP entries cannot enter a managed run implicitly.
	selection, err := catalog.ResolveSelection(string(cfg.RunnerType), cfg.MCPServers)
	if err != nil {
		return err
	}
	if len(cfg.MCPServers) > 0 && (cfg.MCPCatalogDigest == "" || selection.Digest != cfg.MCPCatalogDigest) {
		return fmt.Errorf("shared MCP definitions changed after run admission; review and create a new run with the current catalog")
	}
	runDir, err := runstate.RunDir(root, runID)
	if err != nil {
		return err
	}
	if selection.AdapterID == "codex" {
		return prepareCodexRunMCPConfig(runDir, sessionEnv, selection.Config)
	}
	targetDir := filepath.Join(runDir, RuntimeDirName, "mcp")
	target := filepath.Join(targetDir, selection.Digest+".json")
	if err := writeContentAddressedPrivate(targetDir, target, selection.Config); err != nil {
		return err
	}
	if sessionEnv == nil {
		return fmt.Errorf("MCP selection requires a mutable run environment")
	}
	sessionEnv[claudeMCPConfigEnv] = target
	return nil
}

func prepareCodexRunMCPConfig(runDir string, sessionEnv map[string]string, selection []byte) error {
	if sessionEnv == nil {
		return fmt.Errorf("MCP selection requires a mutable run environment")
	}
	home := filepath.Join(runDir, RuntimeDirName, "codex")
	if got := filepath.Clean(sessionEnv["CODEX_HOME"]); got != filepath.Clean(home) {
		return fmt.Errorf("Codex MCP selection requires the run-scoped CODEX_HOME")
	}
	configPath := filepath.Join(home, "config.toml")
	existing, err := os.ReadFile(configPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read run-scoped Codex config: %w", err)
	}
	config := map[string]any{}
	if len(existing) > 0 {
		if err := toml.Unmarshal(existing, &config); err != nil {
			return fmt.Errorf("parse run-scoped Codex config: %w", err)
		}
	}
	selected := map[string]any{}
	if err := json.Unmarshal(selection, &selected); err != nil {
		return fmt.Errorf("parse selected Codex MCP config: %w", err)
	}
	config["mcp_servers"] = selected["mcp_servers"]
	merged, err := toml.Marshal(config)
	if err != nil {
		return err
	}
	if err := writePrivateConfigAtomic(home, configPath, merged); err != nil {
		return fmt.Errorf("write run-scoped Codex MCP selection: %w", err)
	}
	return nil
}

func writePrivateConfigAtomic(dir, path string, data []byte) error {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".config.toml-%x.tmp", nonce[:]))
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(tmp)
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func writeContentAddressedPrivate(dir, path string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if existing, err := os.ReadFile(path); err == nil {
		if !bytes.Equal(existing, data) {
			return fmt.Errorf("content-addressed MCP config differs from expected bytes")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o400)
	if os.IsExist(err) {
		existing, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(existing, data) {
			return fmt.Errorf("content-addressed MCP config differs from expected bytes")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
