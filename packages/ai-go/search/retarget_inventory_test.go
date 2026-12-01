package aisearch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestInventoryQdrantCollectionsReadsSentinelAndNeverWrites [REQ:REQ-P1-018]
func TestInventoryQdrantCollectionsReadsSentinelAndNeverWrites(t *testing.T) {
	const collection = "architecture-cartographer-domain-map"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && !strings.HasSuffix(r.URL.Path, "/points/count") {
			t.Fatalf("inventory used %s %s; inventory must be read-only", r.Method, r.URL.Path)
		}
		switch {
		case r.URL.Path == "/aliases":
			_, _ = w.Write([]byte(`{"result":{"aliases":[{"alias_name":"architecture-cartographer-domains","collection_name":"` + collection + `"}]}}`))
		case r.URL.Path == "/collections":
			_, _ = w.Write([]byte(`{"result":{"collections":[{"name":"` + collection + `"}]}}`))
		case r.URL.Path == "/collections/"+collection:
			_, _ = w.Write([]byte(`{"result":{"config":{"params":{"vectors":{"size":768,"distance":"Cosine"}}}}}`))
		case strings.HasSuffix(r.URL.Path, "/points/"+PointIDFor(metaIDPrefix, collection, 0, 1)):
			_, _ = w.Write([]byte(`{"result":{"payload":{"__aisearch_meta__":true,"model":"nomic-embed-text","role":"embedding.default","dense_size":768,"policy_schema_version":"v2","dense_distance":"Cosine"}}}`))
		case strings.HasSuffix(r.URL.Path, "/points/count"):
			_, _ = w.Write([]byte(`{"result":{"count":43}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	entries, err := InventoryQdrantCollections(context.Background(), server.URL, "")
	if err != nil {
		t.Fatalf("InventoryQdrantCollections: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("inventory length = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry.Metadata.Model != "nomic-embed-text" || entry.Metadata.Dimensions != 768 || entry.Metadata.Role != "embedding.default" {
		t.Fatalf("unexpected metadata: %+v", entry.Metadata)
	}
	if entry.PointCount != 42 || entry.Distance != "Cosine" || !entry.SentinelPresent || entry.SentinelStatus != SentinelComplete || !entry.AliasTarget || len(entry.QdrantAliases) != 1 || entry.QdrantAliases[0] != "architecture-cartographer-domains" {
		t.Fatalf("unexpected inventory entry: %+v", entry)
	}
}

func TestInventoryQdrantCollectionsReportsVerifiedAndUnknownRecipeIdentity(t *testing.T) {
	const physicalGeneration = "owner_docs--generation--arm-1"
	recipe := fixtureEmbeddingRecipe(t, "local/e5-small", 384)
	verifiedPayload, err := json.Marshal(map[string]any{
		metaMarkerKey: true, metaModelKey: "local/e5-small", metaRoleKey: "embedding.default",
		metaDenseSizeKey: 384, metaDenseDistanceKey: "Cosine", metaPolicySchemaKey: "policy-v2",
		metaRecipeIDKey: recipe.ID(), metaRecipeCanonicalKey: string(recipe.Canonical()),
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/points/count") {
			if r.Method != http.MethodPost {
				t.Fatalf("exact point count method=%s; want read-only POST", r.Method)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || strings.TrimSpace(string(body)) != `{"exact":true}` {
				t.Fatalf("point count request body=%q err=%v; want exact read query", body, err)
			}
		} else if r.Method != http.MethodGet {
			t.Fatalf("inventory used mutating/non-read method %s %s", r.Method, r.URL.Path)
		}
		switch {
		case r.URL.Path == "/aliases":
			_, _ = w.Write([]byte(`{"result":{"aliases":[{"alias_name":"owner_docs","collection_name":"` + physicalGeneration + `"}]}}`))
		case r.URL.Path == "/collections":
			_, _ = w.Write([]byte(`{"result":{"collections":[{"name":"` + physicalGeneration + `"},{"name":"legacy"}]}}`))
		case r.URL.Path == "/collections/"+physicalGeneration:
			_, _ = w.Write([]byte(`{"result":{"disk_data_size":2048,"config":{"params":{"vectors":{"size":384,"distance":"Cosine"}}}}}`))
		case r.URL.Path == "/collections/legacy":
			_, _ = w.Write([]byte(`{"result":{"config":{"params":{"vectors":{"size":768,"distance":"Cosine"}}}}}`))
		case strings.HasSuffix(r.URL.Path, "/points/count"):
			_, _ = w.Write([]byte(`{"result":{"count":4}}`))
		case strings.Contains(r.URL.Path, "/collections/"+physicalGeneration+"/points/"):
			_, _ = fmt.Fprintf(w, `{"result":{"payload":%s}}`, verifiedPayload)
		case strings.Contains(r.URL.Path, "/collections/legacy/points/"):
			_, _ = w.Write([]byte(`{"result":{"payload":{"__aisearch_meta__":true,"model":"nomic-embed-text","role":"embedding.default","dense_size":768,"policy_schema_version":"v1","dense_distance":"Cosine"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	entries, err := InventoryQdrantCollections(context.Background(), server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	byCollection := map[string]EmbeddingInventoryEntry{}
	for _, entry := range entries {
		byCollection[entry.Store.Collection] = entry
	}
	got := byCollection[physicalGeneration]
	if got.RecipeIdentityStatus != RecipeIdentityVerified || got.Metadata.RecipeID != recipe.ID() || got.Metadata.RecipeCanonical != string(recipe.Canonical()) {
		t.Fatalf("canonical recipe should verify in inventory: %+v", got)
	}
	if !got.AliasTarget || len(got.QdrantAliases) != 1 || got.QdrantAliases[0] != "owner_docs" {
		t.Fatalf("Qdrant alias target relation was omitted: %+v", got)
	}
	if got.PhysicalGenerationID != "arm-1" || got.GenerationIDStatus != GenerationIdentityObserved {
		t.Fatalf("physical generation identity=%q, want arm-1", got.PhysicalGenerationID)
	}
	if !got.QdrantDiskBytesKnown || got.QdrantDiskBytes != 2048 || got.PointCount != 3 {
		t.Fatalf("generation row omitted physical size or points: %+v", got)
	}
	if legacy := byCollection["legacy"]; legacy.RecipeIdentityStatus != RecipeIdentityUnknown || legacy.Metadata.RecipeID != "" {
		t.Fatalf("legacy sentinel should retain an explicit unknown identity: %+v", legacy)
	}
	if byCollection["legacy"].QdrantDiskBytesKnown {
		t.Fatal("missing disk_data_size must remain explicitly unknown")
	}
	if byCollection["legacy"].GenerationIDStatus != GenerationIdentityUnknown || byCollection["legacy"].PhysicalGenerationID != "" {
		t.Fatalf("legacy generation identity must be explicit unknown: %+v", byCollection["legacy"])
	}
}

func TestSummarizeEmbeddingInventorySuppressesPartialTotals(t *testing.T) {
	known := EmbeddingInventoryEntry{QdrantDiskBytes: 1024, QdrantDiskBytesKnown: true}
	second := EmbeddingInventoryEntry{QdrantDiskBytes: 2048, QdrantDiskBytesKnown: true}
	if got := SummarizeEmbeddingInventory([]EmbeddingInventoryEntry{known, second}); !got.QdrantDiskBytesKnown || got.QdrantDiskBytes != 3072 {
		t.Fatalf("complete summary=(%d,%v), want (3072,true)", got.QdrantDiskBytes, got.QdrantDiskBytesKnown)
	}
	unknown := EmbeddingInventoryEntry{QdrantDiskBytes: 0, QdrantDiskBytesKnown: false}
	if got := SummarizeEmbeddingInventory([]EmbeddingInventoryEntry{known, unknown}); got.QdrantDiskBytesKnown || got.QdrantDiskBytes != 0 {
		t.Fatalf("partial summary=(%d,%v), want (0,false)", got.QdrantDiskBytes, got.QdrantDiskBytesKnown)
	}
	max := EmbeddingInventoryEntry{QdrantDiskBytes: 1<<63 - 1, QdrantDiskBytesKnown: true}
	if got := SummarizeEmbeddingInventory([]EmbeddingInventoryEntry{max, second}); got.QdrantDiskBytesKnown || got.QdrantDiskBytes != 0 {
		t.Fatalf("overflow summary=(%d,%v), want (0,false)", got.QdrantDiskBytes, got.QdrantDiskBytesKnown)
	}
	if got := SummarizeEmbeddingInventory(nil); !got.QdrantDiskBytesKnown || got.QdrantDiskBytes != 0 {
		t.Fatalf("empty summary=(%d,%v), want (0,true)", got.QdrantDiskBytes, got.QdrantDiskBytesKnown)
	}
}

func TestInventoryQdrantCollectionsKeepsMalformedDiskMetricUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/aliases":
			_, _ = w.Write([]byte(`{"result":{"aliases":[]}}`))
		case r.URL.Path == "/collections":
			_, _ = w.Write([]byte(`{"result":{"collections":[{"name":"bad-size"},{"name":"negative-size"}]}}`))
		case r.URL.Path == "/collections/bad-size":
			_, _ = w.Write([]byte(`{"result":{"disk_data_size":"oops","config":{"params":{"vectors":{"size":768,"distance":"Cosine"}}}}}`))
		case r.URL.Path == "/collections/negative-size":
			_, _ = w.Write([]byte(`{"result":{"disk_data_size":-1,"config":{"params":{"vectors":{"size":768,"distance":"Cosine"}}}}}`))
		case strings.HasSuffix(r.URL.Path, "/points/count"):
			_, _ = w.Write([]byte(`{"result":{"count":10}}`))
		case strings.Contains(r.URL.Path, "/points/"):
			_, _ = w.Write([]byte(`{"result":{"payload":null}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	entries, err := InventoryQdrantCollections(context.Background(), server.URL, "")
	if err != nil || len(entries) != 2 {
		t.Fatalf("inventory entries=%d err=%v", len(entries), err)
	}
	for _, entry := range entries {
		if entry.PointCount != 10 || entry.QdrantDiskBytesKnown || entry.QdrantDiskBytes != 0 {
			t.Fatalf("malformed/negative storage metric should preserve corpus count and bytes unknown: %+v", entry)
		}
	}
}

func TestInventoryQdrantCollectionsFixedThirtyThreeCollectionCensusMatrix(t *testing.T) {
	const collectionCount = 33
	names := make([]string, collectionCount)
	points := make(map[string]int64, collectionCount)
	sentinelPresent := make(map[string]bool, collectionCount)
	for i := range names {
		if i < 4 {
			names[i] = fmt.Sprintf("owner_docs--generation--gen-%02d", i)
		} else {
			names[i] = fmt.Sprintf("legacy-%02d", i)
		}
		points[names[i]] = int64(100 + i)
		sentinelPresent[names[i]] = i < 21
	}
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/points/count") {
			if r.Method != http.MethodPost {
				t.Fatalf("count method=%s; want read-only exact-count POST", r.Method)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || strings.TrimSpace(string(body)) != `{"exact":true}` {
				t.Fatalf("count request body=%q err=%v", body, err)
			}
			name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/collections/"), "/points/count")
			count := points[name]
			if sentinelPresent[name] {
				count++
			}
			_, _ = fmt.Fprintf(w, `{"result":{"count":%d}}`, count)
			return
		}
		if r.Method != http.MethodGet {
			t.Fatalf("inventory used a mutating request: %s %s", r.Method, r.URL.Path)
		}
		switch {
		case r.URL.Path == "/aliases":
			_, _ = fmt.Fprintf(w, `{"result":{"aliases":[{"alias_name":"owner_docs","collection_name":%q}]}}`, names[0])
		case r.URL.Path == "/collections":
			listed := make([]map[string]string, 0, len(names))
			for _, name := range names {
				listed = append(listed, map[string]string{"name": name})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"collections": listed}})
		case strings.HasPrefix(r.URL.Path, "/collections/") && !strings.Contains(r.URL.Path, "/points/"):
			name := strings.TrimPrefix(r.URL.Path, "/collections/")
			index := -1
			for i, candidate := range names {
				if candidate == name {
					index = i
					break
				}
			}
			if index < 0 {
				http.NotFound(w, r)
				return
			}
			info := map[string]any{"config": map[string]any{"params": map[string]any{"vectors": map[string]any{"size": 768, "distance": "Cosine"}}}}
			if index < 31 {
				info["disk_data_size"] = int64(index * 1024)
			} else if index == 32 {
				info["disk_data_size"] = "invalid"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": info})
		case strings.Contains(r.URL.Path, "/collections/") && strings.Contains(r.URL.Path, "/points/"):
			name := strings.TrimPrefix(strings.SplitN(r.URL.Path, "/points/", 2)[0], "/collections/")
			index := -1
			for i, candidate := range names {
				if candidate == name {
					index = i
					break
				}
			}
			if index >= 21 {
				http.Error(w, `{"status":{"error":"not found"}}`, http.StatusNotFound)
				return
			}
			payload := map[string]any{"__aisearch_meta__": true, "model": "nomic-embed-text"}
			if index < 17 {
				payload["role"] = "embedding.default"
				payload["dense_size"] = 768
				payload["policy_schema_version"] = "v1"
				payload["dense_distance"] = "Cosine"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"payload": payload}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	entries, err := InventoryQdrantCollections(context.Background(), server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != collectionCount || requestCount != 2+3*collectionCount {
		t.Fatalf("rows=%d requests=%d; want %d rows and %d bounded read calls", len(entries), requestCount, collectionCount, 2+3*collectionCount)
	}
	var complete, incomplete, absent, generations, knownBytes int
	var pointTotal int64
	for _, entry := range entries {
		pointTotal += entry.PointCount
		switch entry.SentinelStatus {
		case SentinelComplete:
			complete++
		case SentinelIncomplete:
			incomplete++
		case SentinelAbsent:
			absent++
		}
		if entry.RecipeIdentityStatus != RecipeIdentityUnknown {
			t.Fatalf("legacy census matrix must not invent recipe identity: %+v", entry)
		}
		if entry.GenerationIDStatus == GenerationIdentityObserved {
			generations++
		} else if entry.GenerationIDStatus != GenerationIdentityUnknown {
			t.Fatalf("unexpected generation identity status %q", entry.GenerationIDStatus)
		}
		if entry.QdrantDiskBytesKnown {
			knownBytes++
		}
	}
	if complete != 17 || incomplete != 4 || absent != 12 || generations != 4 || knownBytes != 31 || pointTotal != 3828 {
		t.Fatalf("matrix summary complete/incomplete/absent=%d/%d/%d generations=%d knownBytes=%d points=%d", complete, incomplete, absent, generations, knownBytes, pointTotal)
	}
	summary := SummarizeEmbeddingInventory(entries)
	if summary.QdrantDiskBytesKnown || summary.QdrantDiskBytes != 0 {
		t.Fatalf("incomplete fleet byte summary=(%d,%v), want (0,false)", summary.QdrantDiskBytes, summary.QdrantDiskBytesKnown)
	}
}

func TestInventoryQdrantCollectionsRejectsMalformedMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/aliases" {
			_, _ = w.Write([]byte(`{"result":{"aliases":[]}}`))
			return
		}
		if r.URL.Path == "/collections" {
			_, _ = w.Write([]byte(`{"result":{"collections":[{"name":"broken"}]}}`))
			return
		}
		if r.URL.Path == "/collections/broken" {
			_, _ = w.Write([]byte(`{"result":{"config":{"params":{"vectors":{"size":768}}}}}`))
			return
		}
		if strings.Contains(r.URL.Path, "/points/") {
			_, _ = w.Write([]byte(`{"result":{"payload":null}}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/points/count") {
			_, _ = w.Write([]byte(`{"result":{"count":0}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	entries, err := InventoryQdrantCollections(context.Background(), server.URL, "")
	if err != nil {
		t.Fatalf("inventory should retain an explicit sentinel absence result: %v", err)
	}
	blob, _ := json.Marshal(entries)
	if !strings.Contains(string(blob), `"sentinel_present":false`) {
		t.Fatalf("inventory did not report missing sentinel: %s", blob)
	}
	if entries[0].PointCount != 0 || entries[0].SentinelStatus != SentinelAbsent {
		t.Fatalf("missing sentinel should not be subtracted from corpus count: %+v", entries[0])
	}
}

func TestInventoryQdrantCollectionsReportsIncompleteSentinelAndKeepsCorpusCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/aliases":
			_, _ = w.Write([]byte(`{"result":{"aliases":[{"alias_name":"owner_partial","collection_name":"partial"}]}}`))
		case r.URL.Path == "/collections":
			_, _ = w.Write([]byte(`{"result":{"collections":[{"name":"partial"}]}}`))
		case r.URL.Path == "/collections/partial":
			_, _ = w.Write([]byte(`{"result":{"config":{"params":{"vectors":{"size":768,"distance":"Cosine"}}}}}`))
		case strings.Contains(r.URL.Path, "/points/") && !strings.HasSuffix(r.URL.Path, "/points/count"):
			_, _ = w.Write([]byte(`{"result":{"payload":{"__aisearch_meta__":true,"model":"nomic-embed-text"}}}`))
		case strings.HasSuffix(r.URL.Path, "/points/count"):
			_, _ = w.Write([]byte(`{"result":{"count":12}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	entries, err := InventoryQdrantCollections(context.Background(), server.URL, "")
	if err != nil {
		t.Fatalf("InventoryQdrantCollections: %v", err)
	}
	if len(entries) != 1 || entries[0].SentinelStatus != SentinelIncomplete || !entries[0].SentinelPresent || entries[0].PointCount != 11 {
		t.Fatalf("incomplete sentinel inventory = %+v, want incomplete sentinel and 11 corpus points", entries)
	}
}

func TestPhysicalGenerationIDUsesOnlyExplicitQdrantMarker(t *testing.T) {
	if got := physicalGenerationID("agent-manager_conversation--generation--arm-42"); got != "arm-42" {
		t.Fatalf("physical generation id=%q, want arm-42", got)
	}
	if got := physicalGenerationID("owner_generation_arm-42"); got != "" {
		t.Fatalf("unmarked collection inferred generation id %q", got)
	}
}
