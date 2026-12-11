package aisearch

import "strings"

func newEmbedderWithRunner(role string, run embedderRunner) Embedder {
	if strings.TrimSpace(role) == "" {
		role = defaultEmbedderRole
	}
	return &cliEmbedder{
		bin:  defaultEmbedderBin,
		role: role,
		run:  run,
	}
}
