package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPQdrantGenerationReaderRequiresTokenAndPreservesOwnerReport(t *testing.T) {
	var receivedToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedToken = r.Header.Get("X-Search-Control-Token")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"owner":"agent-manager.runs","namespace":"conversation-search","alias":"agent-manager_conversation-search","activeCollection":"active","qdrantDiskBytes":51,"qdrantDiskBytesKnown":true,"qdrantDiskBytesOverLimit":true,"qdrantDiskBytesLimit":50,"generations":[{"collectionName":"active","state":"active","bytes":42,"qdrantDiskBytes":51,"qdrantDiskBytesKnown":true}]}`))
	}))
	defer server.Close()
	reader := NewHTTPQdrantGenerationReader(func(context.Context, string) (string, error) { return server.URL, nil }, server.Client(), func() string { return "secret" })
	inspection, err := reader.InspectQdrantGenerations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if receivedToken != "secret" || inspection.Owner != "agent-manager.runs" || inspection.Generations[0].Bytes != 42 {
		t.Fatalf("token=%q inspection=%+v", receivedToken, inspection)
	}
	if !inspection.QdrantDiskBytesKnown || !inspection.QdrantDiskBytesOverLimit || inspection.QdrantDiskBytesLimit != 50 || inspection.QdrantDiskBytes != 51 || !inspection.Generations[0].QdrantDiskBytesKnown || inspection.Generations[0].QdrantDiskBytes != 51 || inspection.PhysicalBytesKnown {
		t.Fatalf("lost or conflated owner metrics: %+v", inspection)
	}
	reader.Token = func() string { return "" }
	if _, err := reader.InspectQdrantGenerations(context.Background()); err == nil {
		t.Fatal("missing token unexpectedly succeeded")
	}
}
