package main

import (
	"embed"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
)

//go:embed static/*
var static embed.FS

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "model-studio"}) {
		return
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	bin := strings.TrimSpace(os.Getenv("MODEL_FORGE_BIN"))
	if bin == "" {
		bin = "resource-model-forge"
	}
	root := strings.TrimSpace(os.Getenv("MODEL_FORGE_DATA_ROOT"))
	if root == "" {
		root = strings.TrimSpace(os.Getenv("RESOURCE_DATA_DIR"))
	}
	forge := &Forge{Bin: bin, Root: root, Timeout: 90 * time.Second}
	port := strings.TrimSpace(os.Getenv("API_PORT"))
	if port == "" {
		port = "17555"
	}
	slog.Info("starting model-studio",
		"port", port, "forge_bin", bin, "forge_root", root, "forge_available", forge.Available())
	if err := server.Run(server.Config{
		Handler:      NewServer(forge, static),
		Port:         port,
		BindAddress:  "127.0.0.1",
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 120 * time.Second,
		IdleTimeout:  120 * time.Second,
	}); err != nil {
		slog.Error("model-studio stopped", "error", err)
		os.Exit(1)
	}
}
