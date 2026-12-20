package main

import "testing"

func TestSemanticSearchClientUsesConfiguredQdrantURLBeforeFallbacks(t *testing.T) {
	values := map[string]string{
		"QDRANT_URL":           " https://qdrant.example.test/ ",
		"QDRANT_BASE_URL":      "https://fallback.example.test",
		"RESOURCE_PORT_QDRANT": "6333",
		"QDRANT_COLLECTION":    " customer_embeddings ",
		"QDRANT_API_KEY":       " secret ",
		"OLLAMA_EMBED_ROLE":    " custom.embedding ",
	}
	client := initSemanticSearchClientWithEnv(func(key string) string { return values[key] })
	if client == nil {
		t.Fatal("configured Qdrant should enable semantic search")
	}
	if client.QdrantURL != "https://qdrant.example.test" {
		t.Errorf("Qdrant URL = %q, want primary configured URL with whitespace and trailing slash removed", client.QdrantURL)
	}
	if client.QdrantCollection != "customer_embeddings" || client.QdrantAPIKey != "secret" || client.OllamaRole != "custom.embedding" {
		t.Errorf("client configuration = collection %q, key %q, role %q; want trimmed configured values", client.QdrantCollection, client.QdrantAPIKey, client.OllamaRole)
	}
}

func TestSemanticSearchClientFallsBackAndDefaultsConfiguration(t *testing.T) {
	t.Run("base URL fallback", func(t *testing.T) {
		client := initSemanticSearchClientWithEnv(func(key string) string {
			if key == "QDRANT_BASE_URL" {
				return "https://qdrant.example.test/"
			}
			return ""
		})
		if client == nil || client.QdrantURL != "https://qdrant.example.test" {
			t.Fatalf("client = %#v, want base URL fallback", client)
		}
	})

	t.Run("resource port fallback and defaults", func(t *testing.T) {
		client := initSemanticSearchClientWithEnv(func(key string) string {
			if key == "RESOURCE_PORT_QDRANT" {
				return " 6333 "
			}
			return ""
		})
		if client == nil || client.QdrantURL != "http://localhost:6333" {
			t.Fatalf("client = %#v, want resource port fallback", client)
		}
		if client.QdrantCollection != "api-library_embeddings" || client.OllamaRole != "embedding.default" {
			t.Errorf("defaults = collection %q, role %q", client.QdrantCollection, client.OllamaRole)
		}
	})

	t.Run("missing endpoint disables client", func(t *testing.T) {
		if client := initSemanticSearchClientWithEnv(func(string) string { return "" }); client != nil {
			t.Errorf("client = %#v, want nil when no Qdrant endpoint is configured", client)
		}
	})
}
